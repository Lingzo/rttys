/* SPDX-License-Identifier: MIT */

package main

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"golang.org/x/crypto/bcrypt"

	_ "modernc.org/sqlite"
)

type Database struct {
	db *sql.DB
}

type sqlExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

type DBUser struct {
	ID        int64    `json:"id"`
	Username  string   `json:"username"`
	Password  string   `json:"-"`
	Role      string   `json:"role"`
	Enabled   bool     `json:"enabled"`
	Groups    []string `json:"groups"`
	CreatedAt string   `json:"created_at"`
	UpdatedAt string   `json:"updated_at"`
}

type DeviceNote struct {
	GroupName string `json:"group"`
	DevID     string `json:"devid"`
	Note      string `json:"note"`
	UpdatedAt string `json:"updated_at"`
}

type DeviceHistory struct {
	DevID       string `json:"devid"`
	Description string `json:"description"`
	GroupName   string `json:"group"`
	Note        string `json:"note"`
	LastOnline  string `json:"last_online"`
	FirstSeen   string `json:"first_seen"`
}

// BackupUser is used for backup/restore and includes the password hash.
type BackupUser struct {
	ID           int64    `json:"id"`
	Username     string   `json:"username"`
	PasswordHash string   `json:"password_hash"`
	Role         string   `json:"role"`
	Enabled      bool     `json:"enabled"`
	Groups       []string `json:"groups"`
	CreatedAt    string   `json:"created_at"`
	UpdatedAt    string   `json:"updated_at"`
}

type BackupData struct {
	FormatVersion int               `json:"format_version"`
	Version       string            `json:"version"`
	Timestamp     string            `json:"timestamp"`
	Users         []BackupUser      `json:"users"`
	DeviceNotes   []DeviceNote      `json:"device_notes"`
	DeviceHistory []DeviceHistory   `json:"device_history"`
	GroupTokens   map[string]string `json:"group_tokens"`
}

func InitDB(dbPath string) (*Database, error) {
	db, err := sql.Open("sqlite", dbPath+"?_pragma=journal_mode(wal)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	d := &Database{db: db}

	if err := d.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate database: %w", err)
	}

	log.Info().Msgf("Database initialized: %s", dbPath)
	return d, nil
}

func (d *Database) Close() {
	if d.db != nil {
		d.db.Close()
	}
}

func (d *Database) migrate() error {
	_, err := d.db.Exec(`
		CREATE TABLE IF NOT EXISTS users (
			id         INTEGER PRIMARY KEY AUTOINCREMENT,
			username   TEXT    NOT NULL UNIQUE,
			password   TEXT    NOT NULL,
			role       TEXT    NOT NULL DEFAULT 'user',
			enabled    INTEGER NOT NULL DEFAULT 1,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);

		CREATE TABLE IF NOT EXISTS user_groups (
			id         INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id    INTEGER NOT NULL,
			group_name TEXT    NOT NULL,
			FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
			UNIQUE(user_id, group_name)
		);

		CREATE TABLE IF NOT EXISTS device_notes (
			devid      TEXT PRIMARY KEY,
			note       TEXT    NOT NULL DEFAULT '',
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);

		CREATE TABLE IF NOT EXISTS device_history (
			devid       TEXT PRIMARY KEY,
			description TEXT    NOT NULL DEFAULT '',
			group_name  TEXT    NOT NULL DEFAULT '',
			last_online DATETIME,
			first_seen  DATETIME DEFAULT CURRENT_TIMESTAMP
		);

		CREATE TABLE IF NOT EXISTS audit_logs (
			id         INTEGER PRIMARY KEY AUTOINCREMENT,
			timestamp  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			username   TEXT     NOT NULL DEFAULT '',
			action     TEXT     NOT NULL,
			devid      TEXT     NOT NULL DEFAULT '',
			ip         TEXT     NOT NULL DEFAULT '',
			detail     TEXT     NOT NULL DEFAULT ''
		);

		CREATE TABLE IF NOT EXISTS group_tokens (
			group_name TEXT PRIMARY KEY,
			token      TEXT NOT NULL
		);

		CREATE INDEX IF NOT EXISTS idx_audit_logs_timestamp ON audit_logs(timestamp);
		CREATE INDEX IF NOT EXISTS idx_audit_logs_username  ON audit_logs(username);
		CREATE INDEX IF NOT EXISTS idx_audit_logs_action    ON audit_logs(action);
		CREATE INDEX IF NOT EXISTS idx_audit_logs_devid     ON audit_logs(devid);

		PRAGMA foreign_keys = ON;
	`)
	if err != nil {
		return err
	}
	if err := d.migrateDeviceIdentity(); err != nil {
		return err
	}
	_, err = d.db.Exec(`
		CREATE INDEX IF NOT EXISTS idx_device_history_last_online ON device_history(last_online DESC);
		CREATE INDEX IF NOT EXISTS idx_device_history_group_last_online ON device_history(group_name, last_online DESC);
	`)
	return err
}

// --- User management ---

func hashPassword(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(bytes), err
}

func checkPassword(hashedPassword, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hashedPassword), []byte(password)) == nil
}

// SyncAdminUser ensures the admin user exists with the given password.
// If admin exists, update the password. If not, create it.
func (d *Database) SyncAdminUser(plainPassword string) error {
	hashed, err := hashPassword(plainPassword)
	if err != nil {
		return fmt.Errorf("hash admin password: %w", err)
	}

	var id int64
	err = d.db.QueryRow("SELECT id FROM users WHERE username = 'admin'").Scan(&id)
	if err == sql.ErrNoRows {
		_, err = d.db.Exec(
			"INSERT INTO users (username, password, role, enabled) VALUES ('admin', ?, 'admin', 1)",
			hashed,
		)
		if err != nil {
			return fmt.Errorf("create admin user: %w", err)
		}
		log.Info().Msg("Admin user created")
		return nil
	}
	if err != nil {
		return fmt.Errorf("query admin user: %w", err)
	}

	_, err = d.db.Exec(
		"UPDATE users SET password = ?, updated_at = CURRENT_TIMESTAMP WHERE username = 'admin'",
		hashed,
	)
	if err != nil {
		return fmt.Errorf("update admin password: %w", err)
	}
	log.Info().Msg("Admin user password synced from config")
	return nil
}

// AuthenticateUser verifies username and password, returns the user if valid.
func (d *Database) AuthenticateUser(username, password string) (*DBUser, error) {
	user := &DBUser{}
	err := d.db.QueryRow(
		"SELECT id, username, password, role, enabled FROM users WHERE username = ?",
		username,
	).Scan(&user.ID, &user.Username, &user.Password, &user.Role, &user.Enabled)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query user: %w", err)
	}

	if !user.Enabled {
		return nil, nil
	}

	if !checkPassword(user.Password, password) {
		return nil, nil
	}

	return user, nil
}

func (d *Database) getAllUserGroups() (map[int64][]string, error) {
	rows, err := d.db.Query("SELECT user_id, group_name FROM user_groups ORDER BY user_id, group_name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	grouped := make(map[int64][]string)
	for rows.Next() {
		var uid int64
		var g string
		if err := rows.Scan(&uid, &g); err != nil {
			return nil, err
		}
		grouped[uid] = append(grouped[uid], g)
	}
	return grouped, rows.Err()
}

// GetUsers returns all users with their assigned groups.
func (d *Database) GetUsers() ([]DBUser, error) {
	groupsByUser, err := d.getAllUserGroups()
	if err != nil {
		return nil, err
	}

	rows, err := d.db.Query(
		"SELECT id, username, role, enabled, created_at, updated_at FROM users ORDER BY id",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []DBUser
	for rows.Next() {
		var u DBUser
		if err := rows.Scan(&u.ID, &u.Username, &u.Role, &u.Enabled, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, err
		}
		u.Groups = groupsByUser[u.ID]
		users = append(users, u)
	}
	return users, rows.Err()
}

// GetUsersForBackup returns all users including password hashes for backup purposes.
func (d *Database) GetUsersForBackup() ([]BackupUser, error) {
	groupsByUser, err := d.getAllUserGroups()
	if err != nil {
		return nil, err
	}

	rows, err := d.db.Query(
		"SELECT id, username, password, role, enabled, created_at, updated_at FROM users ORDER BY id",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []BackupUser
	for rows.Next() {
		var u BackupUser
		if err := rows.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Enabled, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, err
		}
		u.Groups = groupsByUser[u.ID]
		users = append(users, u)
	}
	return users, rows.Err()
}

// GetUser returns a single user by ID.
func (d *Database) GetUser(id int64) (*DBUser, error) {
	u := &DBUser{}
	err := d.db.QueryRow(
		"SELECT id, username, role, enabled, created_at, updated_at FROM users WHERE id = ?", id,
	).Scan(&u.ID, &u.Username, &u.Role, &u.Enabled, &u.CreatedAt, &u.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	u.Groups, _ = d.GetUserGroups(u.ID)
	return u, nil
}

// CreateUser creates a new user with the given details.
func (d *Database) CreateUser(username, password, role string, groups []string) (*DBUser, error) {
	hashed, err := hashPassword(password)
	if err != nil {
		return nil, err
	}

	tx, err := d.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	result, err := tx.Exec(
		"INSERT INTO users (username, password, role) VALUES (?, ?, ?)",
		username, hashed, role,
	)
	if err != nil {
		return nil, err
	}

	id, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}

	if err := setUserGroups(tx, id, groups); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return d.GetUser(id)
}

// UpdateUser updates a user's details. Empty password means no change.
func (d *Database) UpdateUser(id int64, password, role string, enabled bool, groups []string) error {
	var hashed string
	if password != "" {
		var err error
		hashed, err = hashPassword(password)
		if err != nil {
			return err
		}
	}

	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if password != "" {
		_, err = tx.Exec(
			"UPDATE users SET password = ?, role = ?, enabled = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
			hashed, role, enabled, id,
		)
	} else {
		_, err = tx.Exec(
			"UPDATE users SET role = ?, enabled = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
			role, enabled, id,
		)
	}
	if err != nil {
		return err
	}

	if err := setUserGroups(tx, id, groups); err != nil {
		return err
	}

	return tx.Commit()
}

// DeleteUser deletes a user by ID.
func (d *Database) DeleteUser(id int64) error {
	_, err := d.db.Exec("DELETE FROM users WHERE id = ?", id)
	return err
}

// GetUserGroups returns the group names assigned to a user.
func (d *Database) GetUserGroups(userID int64) ([]string, error) {
	rows, err := d.db.Query("SELECT group_name FROM user_groups WHERE user_id = ?", userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var groups []string
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			return nil, err
		}
		groups = append(groups, g)
	}
	return groups, rows.Err()
}

// SetUserGroups replaces all group assignments for a user.
func (d *Database) SetUserGroups(userID int64, groups []string) error {
	return setUserGroups(d.db, userID, groups)
}

func setUserGroups(exec sqlExecer, userID int64, groups []string) error {
	_, err := exec.Exec("DELETE FROM user_groups WHERE user_id = ?", userID)
	if err != nil {
		return err
	}

	seen := make(map[string]struct{}, len(groups))
	for _, g := range groups {
		if _, dup := seen[g]; dup {
			continue
		}
		seen[g] = struct{}{}
		_, err := exec.Exec(
			"INSERT INTO user_groups (user_id, group_name) VALUES (?, ?)",
			userID, g,
		)
		if err != nil {
			return err
		}
	}
	return nil
}

// IsUserAllowedGroup checks if a user (by role and ID) can access a group.
func (d *Database) IsUserAllowedGroup(userID int64, role, group string) bool {
	if role == "admin" {
		return true
	}

	var count int
	err := d.db.QueryRow(
		"SELECT COUNT(*) FROM user_groups WHERE user_id = ? AND group_name = ?",
		userID, group,
	).Scan(&count)

	return err == nil && count > 0
}

// GetAllowedGroups returns the list of groups a user can access.
func (d *Database) GetAllowedGroups(userID int64, role string) ([]string, error) {
	if role == "admin" {
		return nil, nil // nil means all groups
	}
	return d.GetUserGroups(userID)
}

// --- Device notes ---

// GetDeviceNote returns the note for a device.
func (d *Database) GetDeviceNote(group, devid string) string {
	var note string
	d.db.QueryRow("SELECT note FROM device_notes WHERE group_name = ? AND devid = ?", group, devid).Scan(&note)
	return note
}

// GetDeviceNotes returns notes for multiple devices using chunked parameterized
// IN queries to avoid N+1 round-trips while staying well within SQLite's bind
// parameter limit.
func (d *Database) GetDeviceNotes(group string, devids []string) map[string]string {
	notes := make(map[string]string)
	if len(devids) == 0 {
		return notes
	}

	const chunkSize = 500
	for start := 0; start < len(devids); start += chunkSize {
		end := start + chunkSize
		if end > len(devids) {
			end = len(devids)
		}
		chunk := devids[start:end]

		placeholders := strings.Repeat("?,", len(chunk))
		placeholders = placeholders[:len(placeholders)-1]

		args := make([]any, 0, len(chunk)+1)
		args = append(args, group)
		for _, id := range chunk {
			args = append(args, id)
		}

		rows, err := d.db.Query(
			"SELECT devid, note FROM device_notes WHERE group_name = ? AND devid IN ("+placeholders+")",
			args...,
		)
		if err != nil {
			log.Error().Err(err).Msg("batch get device notes failed")
			continue
		}
		for rows.Next() {
			var id, note string
			if err := rows.Scan(&id, &note); err == nil {
				notes[id] = note
			}
		}
		rows.Close()
	}
	return notes
}

// SetDeviceNote sets or updates the note for a device.
func (d *Database) SetDeviceNote(group, devid, note string) error {
	_, err := d.db.Exec(`
		INSERT INTO device_notes (group_name, devid, note, updated_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(group_name, devid) DO UPDATE SET note = excluded.note, updated_at = CURRENT_TIMESTAMP`,
		group, devid, note,
	)
	return err
}

// GetAllDeviceNotes returns all stored device notes.
func (d *Database) GetAllDeviceNotes() ([]DeviceNote, error) {
	rows, err := d.db.Query("SELECT group_name, devid, note, updated_at FROM device_notes ORDER BY group_name, devid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var notes []DeviceNote
	for rows.Next() {
		var note DeviceNote
		if err := rows.Scan(&note.GroupName, &note.DevID, &note.Note, &note.UpdatedAt); err != nil {
			return nil, err
		}
		notes = append(notes, note)
	}

	return notes, rows.Err()
}

// --- Device history ---

// RecordDeviceOnline records a device as online (insert or update).
func (d *Database) RecordDeviceOnline(devid, description, group string) {
	_, err := d.db.Exec(`
		INSERT INTO device_history (devid, description, group_name, last_online, first_seen)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		ON CONFLICT(group_name, devid) DO UPDATE SET
			description = excluded.description,
			group_name = excluded.group_name,
			last_online = CURRENT_TIMESTAMP`,
		devid, description, group,
	)
	if err != nil {
		log.Error().Err(err).Msgf("record device online: %s", devid)
	}
}

// RecordDeviceOffline updates the last_online time when a device disconnects.
func (d *Database) RecordDeviceOffline(group, devid string) {
	_, err := d.db.Exec(
		"UPDATE device_history SET last_online = ? WHERE group_name = ? AND devid = ?",
		time.Now().UTC().Format("2006-01-02 15:04:05"), group, devid,
	)
	if err != nil {
		log.Error().Err(err).Msgf("record device offline: %s", devid)
	}
}

// GetDeviceHistory returns historical device records, optionally filtered by group.
func (d *Database) GetDeviceHistory(group string) ([]DeviceHistory, error) {
	var rows *sql.Rows
	var err error

	if group != "" {
		rows, err = d.db.Query(`
			SELECT h.devid, h.description, h.group_name, COALESCE(n.note, ''), h.last_online, h.first_seen
			FROM device_history h
			LEFT JOIN device_notes n ON h.devid = n.devid AND h.group_name = n.group_name
			WHERE h.group_name = ?
			ORDER BY h.last_online DESC`, group)
	} else {
		rows, err = d.db.Query(`
			SELECT h.devid, h.description, h.group_name, COALESCE(n.note, ''), h.last_online, h.first_seen
			FROM device_history h
			LEFT JOIN device_notes n ON h.devid = n.devid AND h.group_name = n.group_name
			ORDER BY h.last_online DESC`)
	}

	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var history []DeviceHistory
	for rows.Next() {
		var h DeviceHistory
		if err := rows.Scan(&h.DevID, &h.Description, &h.GroupName, &h.Note, &h.LastOnline, &h.FirstSeen); err != nil {
			return nil, err
		}
		history = append(history, h)
	}
	return history, rows.Err()
}

// DeleteDeviceHistory deletes a single device history record.
func (d *Database) DeleteDeviceHistory(group, devid string) error {
	_, err := d.db.Exec("DELETE FROM device_history WHERE group_name = ? AND devid = ?", group, devid)
	return err
}

// --- Group tokens ---

// GetGroupToken returns the configured token for a device group.
func (d *Database) GetGroupToken(group string) (string, error) {
	var token string
	err := d.db.QueryRow("SELECT token FROM group_tokens WHERE group_name = ?", group).Scan(&token)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		log.Error().Err(err).Msgf("get group token failed: %q", group)
		return "", err
	}
	return token, nil
}

// SetGroupToken creates or updates the token for a device group.
func (d *Database) SetGroupToken(group, token string) error {
	_, err := d.db.Exec(`
		INSERT INTO group_tokens (group_name, token) VALUES (?, ?)
		ON CONFLICT(group_name) DO UPDATE SET token = excluded.token`,
		group, token,
	)
	return err
}

// DeleteGroupToken removes the token for a device group.
func (d *Database) DeleteGroupToken(group string) error {
	_, err := d.db.Exec("DELETE FROM group_tokens WHERE group_name = ?", group)
	return err
}

// GetAllGroupTokens returns all configured group tokens.
func (d *Database) GetAllGroupTokens() (map[string]string, error) {
	rows, err := d.db.Query("SELECT group_name, token FROM group_tokens")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	groupTokens := make(map[string]string)
	for rows.Next() {
		var group string
		var token string
		if err := rows.Scan(&group, &token); err != nil {
			return nil, err
		}
		groupTokens[group] = token
	}

	return groupTokens, rows.Err()
}

func (d *Database) RestoreBackup(data *BackupData) (err error) {
	if data == nil {
		return fmt.Errorf("restore backup: nil data")
	}

	tx, err := d.db.Begin()
	if err != nil {
		return fmt.Errorf("restore backup: begin transaction: %w", err)
	}

	defer func() {
		if err != nil {
			tx.Rollback()
		}
	}()

	if _, err = tx.Exec("DELETE FROM group_tokens"); err != nil {
		return fmt.Errorf("restore backup: clear group tokens: %w", err)
	}

	for group, token := range data.GroupTokens {
		if _, err = tx.Exec("INSERT INTO group_tokens (group_name, token) VALUES (?, ?)", group, token); err != nil {
			return fmt.Errorf("restore backup: insert group token %q: %w", group, err)
		}
	}

	for _, note := range data.DeviceNotes {
		if data.FormatVersion < 2 {
			// Legacy notes had no group; infer it only from the backup's history.
			for _, h := range data.DeviceHistory {
				if h.DevID == note.DevID {
					note.GroupName = h.GroupName
					break
				}
			}
		}
		if _, err = tx.Exec(`
			INSERT INTO device_notes (group_name, devid, note, updated_at) VALUES (?, ?, ?, ?)
			ON CONFLICT(group_name, devid) DO UPDATE SET note = excluded.note, updated_at = excluded.updated_at`,
			note.GroupName, note.DevID, note.Note, note.UpdatedAt,
		); err != nil {
			return fmt.Errorf("restore backup: upsert device note %q: %w", note.DevID, err)
		}
	}

	for _, history := range data.DeviceHistory {
		if _, err = tx.Exec(`
			INSERT INTO device_history (devid, description, group_name, last_online, first_seen)
			VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(group_name, devid) DO UPDATE SET
				description = excluded.description,
				group_name = excluded.group_name,
				last_online = excluded.last_online,
				first_seen = excluded.first_seen`,
			history.DevID, history.Description, history.GroupName, history.LastOnline, history.FirstSeen,
		); err != nil {
			return fmt.Errorf("restore backup: upsert device history %q: %w", history.DevID, err)
		}
	}

	for _, user := range data.Users {
		if user.Username == "admin" {
			continue
		}

		role := user.Role
		if role == "" {
			role = "user"
		}
		if role != "admin" && role != "user" {
			return fmt.Errorf("restore backup: invalid role %q for user %q", user.Role, user.Username)
		}
		user.Role = role

		var userID int64
		queryErr := tx.QueryRow("SELECT id FROM users WHERE username = ?", user.Username).Scan(&userID)
		switch queryErr {
		case nil:
			pwHash := user.PasswordHash
			if pwHash != "" {
				if _, err = tx.Exec(
					"UPDATE users SET password = ?, role = ?, enabled = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
					pwHash, user.Role, user.Enabled, userID,
				); err != nil {
					return fmt.Errorf("restore backup: update user %q: %w", user.Username, err)
				}
			} else {
				if _, err = tx.Exec(
					"UPDATE users SET role = ?, enabled = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
					user.Role, user.Enabled, userID,
				); err != nil {
					return fmt.Errorf("restore backup: update user %q: %w", user.Username, err)
				}
			}
		case sql.ErrNoRows:
			pwHash := user.PasswordHash
			if pwHash == "" {
				pwHash, err = hashPassword("changeme")
				if err != nil {
					return fmt.Errorf("restore backup: hash fallback password: %w", err)
				}
			}
			result, execErr := tx.Exec(
				"INSERT INTO users (username, password, role, enabled) VALUES (?, ?, ?, ?)",
				user.Username, pwHash, user.Role, user.Enabled,
			)
			if execErr != nil {
				return fmt.Errorf("restore backup: create user %q: %w", user.Username, execErr)
			}

			userID, err = result.LastInsertId()
			if err != nil {
				return fmt.Errorf("restore backup: get user id %q: %w", user.Username, err)
			}
		default:
			return fmt.Errorf("restore backup: query user %q: %w", user.Username, queryErr)
		}

		if err = setUserGroups(tx, userID, user.Groups); err != nil {
			return fmt.Errorf("restore backup: set groups for user %q: %w", user.Username, err)
		}
	}

	if err = tx.Commit(); err != nil {
		return fmt.Errorf("restore backup: commit transaction: %w", err)
	}

	return nil
}

// --- Audit logs ---

// AuditLog represents a single audit log entry.
type AuditLog struct {
	ID        int64  `json:"id"`
	Timestamp string `json:"timestamp"`
	Username  string `json:"username"`
	Action    string `json:"action"`
	DevID     string `json:"devid"`
	GroupName string `json:"group"`
	IP        string `json:"ip"`
	Detail    string `json:"detail"`
}

// AuditLogFilter holds query filters for GetAuditLogs.
type AuditLogFilter struct {
	Username  string
	Action    string
	DevID     string
	StartTime string
	EndTime   string
	Page      int
	PageSize  int
}

// AddAuditLog inserts a new audit log entry.
func (d *Database) AddAuditLog(username, action, devid, ip, detail string, groups ...string) {
	group := ""
	if len(groups) > 0 {
		group = groups[0]
	}
	_, err := d.db.Exec(
		"INSERT INTO audit_logs (username, action, devid, ip, detail, group_name) VALUES (?, ?, ?, ?, ?, ?)",
		username, action, devid, ip, detail, group,
	)
	if err != nil {
		log.Error().Err(err).Msg("add audit log failed")
	}
}

// GetAuditLogs returns paginated audit log entries matching the filter.
// Returns (logs, total, error).
func (d *Database) GetAuditLogs(f AuditLogFilter) ([]AuditLog, int, error) {
	if f.Page <= 0 {
		f.Page = 1
	}
	if f.PageSize <= 0 || f.PageSize > 200 {
		f.PageSize = 20
	}

	where := "WHERE 1=1"
	args := []any{}

	if f.Username != "" {
		where += " AND username LIKE ?"
		args = append(args, "%"+f.Username+"%")
	}
	if f.Action != "" {
		where += " AND action = ?"
		args = append(args, f.Action)
	}
	if f.DevID != "" {
		where += " AND devid LIKE ?"
		args = append(args, "%"+f.DevID+"%")
	}
	if f.StartTime != "" {
		where += " AND timestamp >= ?"
		args = append(args, f.StartTime)
	}
	if f.EndTime != "" {
		where += " AND timestamp <= ?"
		args = append(args, f.EndTime)
	}

	var total int
	countArgs := make([]any, len(args))
	copy(countArgs, args)
	err := d.db.QueryRow("SELECT COUNT(*) FROM audit_logs "+where, countArgs...).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	offset := (f.Page - 1) * f.PageSize
	queryArgs := append(args, f.PageSize, offset)
	rows, err := d.db.Query(
		"SELECT id, timestamp, username, action, devid, ip, detail, group_name FROM audit_logs "+
			where+" ORDER BY timestamp DESC LIMIT ? OFFSET ?",
		queryArgs...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var logs []AuditLog
	for rows.Next() {
		var l AuditLog
		if err := rows.Scan(&l.ID, &l.Timestamp, &l.Username, &l.Action, &l.DevID, &l.IP, &l.Detail, &l.GroupName); err != nil {
			return nil, 0, err
		}
		logs = append(logs, l)
	}
	return logs, total, rows.Err()
}
