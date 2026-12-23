#!/bin/sh
set -e

VERSION=$(grep 'const RttysVersion' main.go | cut -d'"' -f2 | sed 's/^v//')

GitCommit=$(git log --pretty=format:"%h" -1)
BuildTime=$(date +%FT%T%z)

[ $# -lt 2 ] && {
	echo "Usage: $0 linux amd64"
	exit 1
}

[ -d assets/dist ] || {
	echo "Please build ui first"
	exit 1
}

generate() {
	local os="$1"
	local arch="$2"
	local dir="rttys-$VERSION-$os-$arch"
	local bin="rttys"

	rm -rf "$dir"
	mkdir "$dir"
	cp rttys.conf "$dir/"

	if [ "$os" = "windows" ]; then
		bin="rttys.exe"
	else
		cp rttys.service "$dir/"
	fi

	if [ "${BUNDLE_CLIENTS:-}" = "1" ]; then
		mkdir "$dir/clients"
		for client in rtty-linux-amd64 rtty-linux-arm64 rtty-windows-amd64.exe; do
			source="../dist/clients/$client"
			[ -s "$source" ] || { echo "Missing release client: $source" >&2; exit 1; }
			cp "$source" "$dir/clients/"
		done
	fi

	GOOS="$os" GOARCH="$arch" CGO_ENABLED=0 go build -ldflags="-s -w -X main.GitCommit=$GitCommit -X main.BuildTime=$BuildTime" -o "$dir/$bin"

	if [ -n "${COMPRESS:-}" ]; then
		tar -jcf "$dir.tar.bz2" "$dir"
		rm -rf "$dir"
	fi
}

generate "$1" "$2"
