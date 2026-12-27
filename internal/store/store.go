// Package store persists registered machines in SQLite.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

var (
	ErrNotFound     = errors.New("machine not found")
	ErrDuplicateMAC = errors.New("a machine with this MAC address already exists")
)

// migrations are applied in order; PRAGMA user_version records how many have
// run. Only ever append to this list.
var migrations = []string{
	`CREATE TABLE machines (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		name       TEXT    NOT NULL,
		mac        TEXT    NOT NULL UNIQUE,
		broadcast  TEXT    NOT NULL,
		port       INTEGER NOT NULL,
		host       TEXT    NOT NULL,
		check_port INTEGER NOT NULL
	)`,
}

const columns = `id, name, mac, broadcast, port, host, check_port`

type Store struct{ db *sql.DB }

// Open opens the database file at path, creating and migrating it as needed.
func Open(ctx context.Context, path string) (*Store, error) {
	dsn := (&url.URL{
		Scheme:   "file",
		Opaque:   (&url.URL{Path: path}).EscapedPath(),
		RawQuery: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)",
	}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := migrate(ctx, db); err != nil {
		db.Close()
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	return &Store{db}, nil
}

func migrate(ctx context.Context, db *sql.DB) error {
	var version int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version > len(migrations) {
		return fmt.Errorf("schema version %d is newer than this build supports", version)
	}
	for i := version; i < len(migrations); i++ {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, migrations[i])
		if err == nil {
			_, err = tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, i+1))
		}
		if err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Close() error { return s.db.Close() }

// Ping reports whether the database is usable.
func (s *Store) Ping(ctx context.Context) error {
	var n int
	return s.db.QueryRowContext(ctx, `SELECT count(*) FROM machines`).Scan(&n)
}

// List returns all machines ordered by name.
func (s *Store) List(ctx context.Context) ([]Machine, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+columns+` FROM machines ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ms := []Machine{}
	for rows.Next() {
		m, err := scan(rows)
		if err != nil {
			return nil, err
		}
		ms = append(ms, m)
	}
	return ms, rows.Err()
}

func (s *Store) Get(ctx context.Context, id int64) (Machine, error) {
	m, err := scan(s.db.QueryRowContext(ctx, `SELECT `+columns+` FROM machines WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	return m, err
}

// Create inserts m, which must be normalized, and sets its ID.
func (s *Store) Create(ctx context.Context, m *Machine) error {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO machines (name, mac, broadcast, port, host, check_port) VALUES (?, ?, ?, ?, ?, ?)`,
		m.Name, m.MAC, m.Broadcast, m.Port, m.Host, m.CheckPort)
	if err != nil {
		return mapErr(err)
	}
	m.ID, err = res.LastInsertId()
	return err
}

// Update replaces the machine with m.ID. m must be normalized.
func (s *Store) Update(ctx context.Context, m Machine) error {
	return affectOne(s.db.ExecContext(ctx,
		`UPDATE machines SET name = ?, mac = ?, broadcast = ?, port = ?, host = ?, check_port = ? WHERE id = ?`,
		m.Name, m.MAC, m.Broadcast, m.Port, m.Host, m.CheckPort, m.ID))
}

func (s *Store) Delete(ctx context.Context, id int64) error {
	return affectOne(s.db.ExecContext(ctx, `DELETE FROM machines WHERE id = ?`, id))
}

func affectOne(res sql.Result, err error) error {
	if err != nil {
		return mapErr(err)
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

func mapErr(err error) error {
	if e, ok := errors.AsType[*sqlite.Error](err); ok && e.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		return ErrDuplicateMAC
	}
	return err
}

func scan(row interface{ Scan(...any) error }) (m Machine, err error) {
	err = row.Scan(&m.ID, &m.Name, &m.MAC, &m.Broadcast, &m.Port, &m.Host, &m.CheckPort)
	return m, err
}
