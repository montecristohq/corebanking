// Package sqlstore provides a database/sql implementation of the core banking
// store. It is written against SQLite-compatible SQL but the interface is
// database-agnostic; any driver that supports database/sql can be used.
package sqlstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite" // register "sqlite" driver
)

// Store is the top-level database store. All service operations interact with
// the database through this type. It holds a connection pool and the chain
// manager for signing version records.
type Store struct {
	db *sql.DB
}

// Open opens an existing SQLite database and verifies the schema is present.
// The schema must already exist (apply iac/dm/sqlite/schema.sql first).
// Exception: in-memory databases (dsn == ":memory:") have the schema applied
// automatically, which enables testing without an external setup step.
func Open(dsn string) (*Store, error) {
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("sqlstore: open: %w", err)
	}
	// SQLite performs best with a single writer; allow multiple readers.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	if dsn == ":memory:" {
		// In-memory: initialise schema automatically (test/development convenience).
		if err := applySchema(db); err != nil {
			db.Close()
			return nil, fmt.Errorf("sqlstore: apply schema: %w", err)
		}
	} else {
		// File-backed database: schema must have been applied externally.
		if err := verifySchema(db); err != nil {
			db.Close()
			return nil, err
		}
	}
	return &Store{db: db}, nil
}

// OpenPostgres opens a PostgreSQL database and verifies the schema is present.
// The schema must already exist (apply iac/dm/postgres/schema.sql first).
// The caller is responsible for importing the appropriate driver (e.g. github.com/lib/pq).
func OpenPostgres(db *sql.DB) (*Store, error) {
	if err := verifySchema(db); err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

// Close closes the underlying database connection pool.
func (s *Store) Close() error { return s.db.Close() }

// DB returns the underlying *sql.DB for advanced use cases.
func (s *Store) DB() *sql.DB { return s.db }

// applySchema executes the full DDL against the database.
// Used only for in-memory databases; production databases use external DDL scripts.
func applySchema(db *sql.DB) error {
	_, err := db.Exec(schema)
	return err
}

// requiredTables lists a representative set of tables that must exist.
// If any are absent the application refuses to start.
var requiredTables = []string{
	"identity",
	"identity_version",
	"account",
	"account_version",
	"bucket_definition",
	"bucket_version",
	"bucket_balance",
	"ledger_entry",
	"transaction_record",
	"kyc_record",
	"fx_conversion_request",
	"sweep_rule_definition",
	"daily_balance_snapshot",
}

// verifySchema checks that required tables exist in the database.
// Returns an error naming the first missing table.
func verifySchema(db *sql.DB) error {
	for _, tbl := range requiredTables {
		row := db.QueryRow(
			`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, tbl)
		var n int
		if err := row.Scan(&n); err != nil {
			// Try PostgreSQL information_schema fallback.
			row2 := db.QueryRow(
				`SELECT COUNT(*) FROM information_schema.tables WHERE table_name=$1`, tbl)
			if err2 := row2.Scan(&n); err2 != nil {
				return fmt.Errorf("sqlstore: cannot verify schema: %w", err)
			}
		}
		if n == 0 {
			return fmt.Errorf("sqlstore: required table %q not found; "+
				"apply iac/dm/<dialect>/schema.sql before starting the application", tbl)
		}
	}
	return nil
}

// withTx executes fn inside a serialisable transaction.
// If fn returns an error the transaction is rolled back; otherwise it is committed.
// The context (with any deadline already set by the caller) is propagated to all
// database calls.
func withTx(ctx context.Context, db *sql.DB, fn func(context.Context, *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	if err := fn(ctx, tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

// ts converts a time.Time to the RFC3339Nano string used in TEXT columns.
func ts(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

// pt parses a TEXT column into a time.Time.
func pt(s string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, s)
}

// nullableTS converts a nullable TEXT timestamp column into *time.Time.
func nullableTS(ns sql.NullString) *time.Time {
	if !ns.Valid {
		return nil
	}
	t, err := pt(ns.String)
	if err != nil {
		return nil
	}
	return &t
}

// tsPtr converts *time.Time to sql.NullString for nullable TEXT columns.
func tsPtr(t *time.Time) sql.NullString {
	if t == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: ts(*t), Valid: true}
}

// nullInt converts an *int64 pointer to sql.NullInt64.
func nullInt(p *int64) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *p, Valid: true}
}

// nullStr converts a string pointer to sql.NullString.
func nullStrPtr(p *string) sql.NullString {
	if p == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *p, Valid: true}
}

// nullStr converts an empty string to a sql.NullString (null when "").
func nullStr(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}
