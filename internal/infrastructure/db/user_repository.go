package db

import (
	"2L1nk/internal/models"
	"database/sql"
	"errors"
	"fmt"
)

type UserRecord struct {
	Fingerprint     string
	PublicKey       string // base64-encoded Ed25519
	X25519PublicKey string // base64-encoded X25519
	Username        string
	Mode            int
	CreatedAt       int64
}

type UserRepository struct {
	db *sql.DB
}

func NewUserRepository(db *sql.DB) *UserRepository {
	return &UserRepository{db: db}
}

// GetByFingerprint returns the user with the given fingerprint, or nil if not found.
func (r *UserRepository) GetByFingerprint(fingerprint string) (*UserRecord, error) {
	row := r.db.QueryRow(
		`SELECT fingerprint, public_key, x25519_public_key, username, mode, created_at FROM users WHERE fingerprint = ?`,
		fingerprint,
	)
	u := &UserRecord{}
	err := row.Scan(&u.Fingerprint, &u.PublicKey, &u.X25519PublicKey, &u.Username, &u.Mode, &u.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get user by fingerprint: %w", err)
	}
	return u, nil
}

// Create inserts a new user row.
func (r *UserRepository) Create(u *UserRecord) error {
	_, err := r.db.Exec(
		`INSERT INTO users (fingerprint, public_key, x25519_public_key, username, mode, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		u.Fingerprint, u.PublicKey, u.X25519PublicKey, u.Username, u.Mode, u.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("create user: %w", err)
	}
	return nil
}

// GetAllUsers returns all users, ephemeral ones included.
func (r *UserRepository) GetAllUsers() ([]UserRecord, error) {
	rows, err := r.db.Query(
		`SELECT fingerprint, public_key, x25519_public_key, username, mode, created_at FROM users`,
	)
	if err != nil {
		return nil, fmt.Errorf("get all users: %w", err)
	}
	defer rows.Close()

	var users []UserRecord
	for rows.Next() {
		var u UserRecord
		if err := rows.Scan(&u.Fingerprint, &u.PublicKey, &u.X25519PublicKey, &u.Username, &u.Mode, &u.CreatedAt); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// UpdateUsername overwrites the stored username for the given fingerprint.
func (r *UserRepository) UpdateUsername(fingerprint, username string) error {
	_, err := r.db.Exec(
		`UPDATE users SET username = ? WHERE fingerprint = ?`,
		username, fingerprint,
	)
	if err != nil {
		return fmt.Errorf("update username: %w", err)
	}
	return nil
}

// UsernameExists reports whether a persistent user holds the given username.
// Ephemeral rows are skipped: their keys die with the session, so their name
// is taken only while a live session uses it (checked by the gate service).
// TOCTOU between this check and a subsequent insert/update is
// acceptable in the current schema (no UNIQUE index yet — see audit V-14).
func (r *UserRepository) UsernameExists(username string) (bool, error) {
	var one int
	err := r.db.QueryRow(
		`SELECT 1 FROM users WHERE username = ? AND mode = ? LIMIT 1`,
		username, int(models.UserModePersistent),
	).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("username exists: %w", err)
	}
	return true, nil
}
