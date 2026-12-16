/* SPDX-License-Identifier: MIT */

package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog/log"
	"github.com/zhaojh329/rttys/v5/proto"
)

const (
	tlsHandshakeRecordType byte = 0x16
	autoCertValidityYears       = 100
)

type prefixedConn struct {
	net.Conn
	first    byte
	hasFirst bool
}

func (c *prefixedConn) Read(p []byte) (int, error) {
	if c.hasFirst && len(p) > 0 {
		p[0] = c.first
		c.hasFirst = false
		return 1, nil
	}
	return c.Conn.Read(p)
}

func (srv *RttyServer) setupDeviceTLS() (*tls.Config, error) {
	tlsCfg, certPEM, err := loadOrGenerateDeviceTLS(&srv.cfg)
	if err != nil {
		return nil, err
	}
	srv.mu.Lock()
	srv.devTLSConfig = tlsCfg
	srv.devCertPEM = certPEM
	srv.mu.Unlock()
	return tlsCfg, nil
}

func (srv *RttyServer) getDeviceTLSConfig() *tls.Config {
	srv.mu.RLock()
	defer srv.mu.RUnlock()
	return srv.devTLSConfig
}

func (srv *RttyServer) getDeviceCertPEM() []byte {
	srv.mu.RLock()
	defer srv.mu.RUnlock()
	return srv.devCertPEM
}

func loadOrGenerateDeviceTLS(cfg *Config) (*tls.Config, []byte, error) {
	if cfg.SslCert != "" && cfg.SslKey != "" {
		cert, err := tls.LoadX509KeyPair(cfg.SslCert, cfg.SslKey)
		if err != nil {
			return nil, nil, err
		}
		certPEM, err := os.ReadFile(cfg.SslCert)
		if err != nil {
			return nil, nil, err
		}
		tlsCfg := &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		}
		if cfg.CaCert != "" {
			caCert, err := os.ReadFile(cfg.CaCert)
			if err != nil {
				return nil, nil, err
			}
			caCertPool := x509.NewCertPool()
			caCertPool.AppendCertsFromPEM(caCert)
			tlsCfg.ClientCAs = caCertPool
			tlsCfg.ClientAuth = tls.RequireAndVerifyClientCert
		}
		return tlsCfg, certPEM, nil
	}

	if !cfg.SSLAuto {
		return nil, nil, nil
	}

	certPath, keyPath := autoCertPaths(cfg.DBPath)
	hosts := collectAutoCertHosts(cfg.SSLHosts)

	// Reuse existing auto-generated certificate if it is still valid and covers
	// all explicitly configured ssl-hosts.
	if certPath != "" {
		if cert, certPEM, ok := loadExistingAutoCert(certPath, keyPath, parseSSLHosts(cfg.SSLHosts)); ok {
			log.Info().Msgf("Loaded auto-generated device TLS certificate: %s", certPath)
			return &tls.Config{
				Certificates: []tls.Certificate{cert},
				MinVersion:   tls.VersionTLS12,
			}, certPEM, nil
		}
	}

	certPEM, keyPEM, err := generateSelfSignedCert(hosts, autoCertValidityYears)
	if err != nil {
		return nil, nil, fmt.Errorf("generate auto TLS certificate: %w", err)
	}

	if certPath != "" {
		if err := os.MkdirAll(filepath.Dir(certPath), 0755); err != nil {
			return nil, nil, fmt.Errorf("create auto TLS cert dir: %w", err)
		}
		if err := os.WriteFile(certPath, certPEM, 0644); err != nil {
			return nil, nil, fmt.Errorf("write auto TLS cert: %w", err)
		}
		if err := os.WriteFile(keyPath, keyPEM, 0600); err != nil {
			return nil, nil, fmt.Errorf("write auto TLS key: %w", err)
		}
		log.Info().Msgf("Generated 100-year auto device TLS certificate: %s", certPath)
	}

	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, nil, err
	}

	return &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}, certPEM, nil
}

func autoCertPaths(dbPath string) (string, string) {
	if dbPath == "" || dbPath == ":memory:" || strings.HasPrefix(dbPath, "file::memory:") {
		return "", ""
	}
	dir := filepath.Dir(dbPath)
	return filepath.Join(dir, "rttys-auto.crt"), filepath.Join(dir, "rttys-auto.key")
}

func parseSSLHosts(raw string) []string {
	var hosts []string
	for _, part := range strings.Split(raw, ",") {
		h := strings.TrimSpace(part)
		if h != "" {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

func collectAutoCertHosts(configured string) []string {
	seen := make(map[string]struct{})
	var hosts []string
	add := func(h string) {
		h = strings.TrimSpace(h)
		if h == "" {
			return
		}
		if _, ok := seen[h]; ok {
			return
		}
		seen[h] = struct{}{}
		hosts = append(hosts, h)
	}

	for _, h := range parseSSLHosts(configured) {
		add(h)
	}
	add("127.0.0.1")
	add("::1")
	add("localhost")
	if hn, err := os.Hostname(); err == nil {
		add(hn)
	}
	if ifaces, err := net.InterfaceAddrs(); err == nil {
		for _, addr := range ifaces {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip != nil && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() {
				add(ip.String())
			}
		}
	}
	return hosts
}

func loadExistingAutoCert(certPath, keyPath string, requiredHosts []string) (tls.Certificate, []byte, bool) {
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return tls.Certificate{}, nil, false
	}
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return tls.Certificate{}, nil, false
	}
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return tls.Certificate{}, nil, false
	}
	parsed, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return tls.Certificate{}, nil, false
	}
	now := time.Now()
	if now.Before(parsed.NotBefore) || now.AddDate(1, 0, 0).After(parsed.NotAfter) {
		return tls.Certificate{}, nil, false
	}
	for _, h := range requiredHosts {
		if err := parsed.VerifyHostname(h); err != nil {
			return tls.Certificate{}, nil, false
		}
	}
	return cert, certPEM, true
}

func generateSelfSignedCert(hosts []string, years int) ([]byte, []byte, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}

	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return nil, nil, err
	}

	now := time.Now().Add(-5 * time.Minute)
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName:   "rttys-auto",
			Organization: []string{"rttys"},
		},
		NotBefore:             now,
		NotAfter:              now.AddDate(years, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}

	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, h)
		}
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, nil, err
	}

	keyBytes, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return nil, nil, err
	}

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyBytes})
	return certPEM, keyPEM, nil
}

// wrapDeviceConn negotiates TLS or plaintext on a single device port when
// ssl-allow-plain is enabled, peeking the first byte to distinguish TLS
// ClientHello (0x16) from a plaintext rtty register frame (0x00).
func wrapDeviceConn(conn net.Conn, tlsCfg *tls.Config, allowPlain bool) (net.Conn, bool, error) {
	if tlsCfg == nil {
		return conn, false, nil
	}

	deadline := time.Now().Add(WaitRegistTimeout)
	conn.SetDeadline(deadline)

	if !allowPlain {
		tlsConn := tls.Server(conn, tlsCfg)
		if err := tlsConn.Handshake(); err != nil {
			return nil, false, err
		}
		tlsConn.SetDeadline(time.Time{})
		return tlsConn, true, nil
	}

	var first [1]byte
	if _, err := conn.Read(first[:]); err != nil {
		return nil, false, err
	}

	pconn := &prefixedConn{Conn: conn, first: first[0], hasFirst: true}

	switch first[0] {
	case tlsHandshakeRecordType:
		tlsConn := tls.Server(pconn, tlsCfg)
		if err := tlsConn.Handshake(); err != nil {
			return nil, false, err
		}
		tlsConn.SetDeadline(time.Time{})
		return tlsConn, true, nil
	case proto.MsgTypeRegister:
		conn.SetDeadline(time.Time{})
		return pconn, false, nil
	default:
		return nil, false, fmt.Errorf("unexpected initial byte 0x%02x from device", first[0])
	}
}

func isValidClientBinaryName(name string) bool {
	if !strings.HasPrefix(name, "rtty-") || len(name) > 64 {
		return false
	}
	if strings.Contains(name, "..") || strings.ContainsAny(name, "/\\\x00") {
		return false
	}
	for _, r := range name {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return filepath.Base(name) == name
}

func (a *APIServer) handleDownloadClient(c *gin.Context) {
	dir := a.srv.cfg.ClientBinDir
	if dir == "" {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	name := c.Param("filename")
	if !isValidClientBinaryName(name) {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	fullPath := filepath.Join(dir, name)
	info, err := os.Stat(fullPath)
	if err != nil || !info.Mode().IsRegular() {
		c.AbortWithStatus(http.StatusNotFound)
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	c.File(fullPath)
}

func (a *APIServer) handleDeviceCACert(c *gin.Context) {
	certPEM := a.srv.getDeviceCertPEM()
	if len(certPEM) == 0 {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="rtty-ca.crt"`)
	c.Data(http.StatusOK, "application/x-pem-file", certPEM)
}

func (a *APIServer) handleInstallScript(c *gin.Context) {
	scheme := "http"
	if c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	webHost := c.Request.Host
	if webHost == "" {
		webHost = "127.0.0.1:5913"
	}
	defaultHost, _, err := net.SplitHostPort(webHost)
	if err != nil {
		defaultHost = webHost
	}
	_, devPort, err := net.SplitHostPort(a.srv.cfg.AddrDev)
	if err != nil || devPort == "" {
		devPort = "5912"
	}
	serverURL := scheme + "://" + webHost

	script := fmt.Sprintf(`#!/bin/sh
set -eu

SERVER_URL=%q
HOST=%q
PORT=%q
GROUP=""
TOKEN=""
DEV_ID=""
DESC=""
BINARY_URL=""
INSECURE="false"
BIN_PATH="/usr/local/bin/rtty"
CONF_DIR="/etc/rtty"
CONF_PATH="${CONF_DIR}/rtty.conf"
CA_PATH="${CONF_DIR}/ca.crt"

usage() {
  cat <<EOF
Usage: curl -fsSL ${SERVER_URL}/install.sh | sudo sh -s -- [options]
Options:
  -h <host>          rttys server host/IP (default: ${HOST})
  -p <port>          rttys device port (default: ${PORT})
  -g <group>         device group
  -t <token>         authorization token
  -I <id>            device ID (default: auto from MAC/hostname)
  -d <description>   device description
  -u <binary_url>    download URL for rtty binary (optional if already installed)
  -x                 skip TLS certificate hostname/CA verification (insecure)
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    -h|--host) HOST="$2"; shift 2 ;;
    -p|--port) PORT="$2"; shift 2 ;;
    -g|--group) GROUP="$2"; shift 2 ;;
    -t|--token) TOKEN="$2"; shift 2 ;;
    -I|--id) DEV_ID="$2"; shift 2 ;;
    -d|--description) DESC="$2"; shift 2 ;;
    -u|--binary-url) BINARY_URL="$2"; shift 2 ;;
    -x|--insecure) INSECURE="true"; shift 1 ;;
    --help) usage; exit 0 ;;
    *) echo "Unknown option: $1" >&2; usage; exit 1 ;;
  esac
done

if [ "$(id -u)" -ne 0 ]; then
  echo "Please run as root (e.g. with sudo)." >&2
  exit 1
fi

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo "amd64" ;;
    aarch64|arm64) echo "arm64" ;;
    armv7l|armv7*) echo "armv7" ;;
    *) uname -m ;;
  esac
}

arch="$(detect_arch)"
if [ -z "${BINARY_URL}" ]; then
  BINARY_URL="${SERVER_URL}/downloads/rtty-linux-${arch}"
fi

echo "Downloading rtty from ${BINARY_URL}..."
tmp_bin="$(mktemp /tmp/rtty.XXXXXX)"
if curl -fsSL "${BINARY_URL}" -o "${tmp_bin}"; then
  chmod +x "${tmp_bin}"
  mv -f "${tmp_bin}" "${BIN_PATH}"
else
  rm -f "${tmp_bin}"
  if [ -x "${BIN_PATH}" ]; then
    echo "Download unavailable (${BINARY_URL}), reusing existing ${BIN_PATH}."
  else
    echo "Failed to download rtty from ${BINARY_URL}." >&2
    echo "Place rtty-linux-${arch} in the server's client-bin-dir or pass -u <binary_url>." >&2
    exit 1
  fi
fi

if [ -z "${DEV_ID}" ]; then
  mac="$(cat /sys/class/net/*/address 2>/dev/null | grep -v '00:00:00:00:00:00' | head -n 1 | tr -d ':' | tr 'a-f' 'A-F' || true)"
  if [ -n "${mac}" ]; then
    DEV_ID="${mac}"
  else
    DEV_ID="$(hostname | tr -cd 'A-Za-z0-9_-' | cut -c1-32)"
  fi
fi

mkdir -p "${CONF_DIR}"

USE_SSL="false"
if curl -fsSL "${SERVER_URL}/ca.crt" -o "${CA_PATH}.tmp" 2>/dev/null; then
  mv -f "${CA_PATH}.tmp" "${CA_PATH}"
  chmod 644 "${CA_PATH}"
  USE_SSL="true"
  echo "Downloaded server TLS certificate to ${CA_PATH}"
else
  rm -f "${CA_PATH}.tmp"
fi

{
  echo "id: ${DEV_ID}"
  echo "host: ${HOST}"
  echo "port: ${PORT}"
  echo "reconnect: true"
  [ -n "${GROUP}" ] && echo "group: ${GROUP}"
  [ -n "${TOKEN}" ] && echo "token: ${TOKEN}"
  [ -n "${DESC}" ] && echo "description: ${DESC}"
  if [ "${USE_SSL}" = "true" ]; then
    echo "ssl: true"
    if [ "${INSECURE}" = "true" ]; then
      echo "insecure: true"
    else
      echo "cacert: ${CA_PATH}"
    fi
  fi
} > "${CONF_PATH}"
chmod 600 "${CONF_PATH}"

if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
  cat > /etc/systemd/system/rtty.service <<EOF
[Unit]
Description=rtty device client
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=${BIN_PATH} --conf ${CONF_PATH}
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF
  systemctl daemon-reload
  systemctl enable --now rtty.service
  systemctl restart rtty.service
  echo "rtty installed and started via systemd (id=${DEV_ID}, ssl=${USE_SSL})."
else
  echo "Config written to ${CONF_PATH}. Start with: ${BIN_PATH} --conf ${CONF_PATH}"
fi
`, serverURL, defaultHost, devPort)

	c.Header("Content-Disposition", `inline; filename="install.sh"`)
	c.Data(http.StatusOK, "text/x-shellscript; charset=utf-8", []byte(script))
}
