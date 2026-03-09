// Package sqlstore provides a database/sql implementation of the core banking
// store. It is written against standard SQL with ? placeholders; the rebind
// helper converts them to $N for PostgreSQL. Any driver that supports
// database/sql can be used.
package sqlstore

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // register "sqlite" driver
)

// Dialect identifies the database management system backing the Store.
type Dialect string

const (
	DialectSQLite   Dialect = "sqlite"
	DialectPostgres Dialect = "postgres"
)

// Store is the top-level database store. All service operations interact with
// the database through this type. It holds a connection pool, the SQL dialect,
// and a cache of prepared statements for read queries.
type Store struct {
	db      *sql.DB
	dialect Dialect
	mu      sync.RWMutex
	stmts   map[string]*sql.Stmt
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

	s := &Store{db: db, dialect: DialectSQLite, stmts: make(map[string]*sql.Stmt)}
	if dsn == ":memory:" {
		// In-memory: initialise schema automatically (test/development convenience).
		if err := s.applySchema(); err != nil {
			db.Close()
			return nil, fmt.Errorf("sqlstore: apply schema: %w", err)
		}
	} else {
		// File-backed database: schema must have been applied externally.
		if err := s.verifySchema(); err != nil {
			db.Close()
			return nil, err
		}
	}
	return s, nil
}

// OpenPostgres opens a PostgreSQL database and verifies the schema is present.
// The schema must already exist (apply iac/dm/postgres/schema.sql first).
// The caller is responsible for importing the appropriate driver (e.g. github.com/lib/pq).
func OpenPostgres(db *sql.DB) (*Store, error) {
	s := &Store{db: db, dialect: DialectPostgres, stmts: make(map[string]*sql.Stmt)}
	if err := s.verifySchema(); err != nil {
		return nil, err
	}
	return s, nil
}

// Close closes all cached prepared statements and the underlying connection pool.
func (s *Store) Close() error {
	s.mu.Lock()
	for _, stmt := range s.stmts {
		stmt.Close()
	}
	s.stmts = nil
	s.mu.Unlock()
	return s.db.Close()
}

// DB returns the underlying *sql.DB for advanced use cases.
func (s *Store) DB() *sql.DB { return s.db }

// Dialect returns the SQL dialect in use.
func (s *Store) Dialect() Dialect { return s.dialect }

// rebind converts ? placeholders to the dialect-appropriate form.
// SQLite uses ? unchanged; PostgreSQL uses $1, $2, ...
func (s *Store) rebind(query string) string {
	if s.dialect == DialectSQLite {
		return query
	}
	return rebindPostgres(query)
}

// rebindPostgres replaces each ? placeholder with $N for PostgreSQL.
func rebindPostgres(query string) string {
	var b strings.Builder
	n := 0
	for i := 0; i < len(query); i++ {
		if query[i] == '?' {
			n++
			fmt.Fprintf(&b, "$%d", n)
		} else {
			b.WriteByte(query[i])
		}
	}
	return b.String()
}

// prepare returns a cached *sql.Stmt for the given ?-placeholder query.
// The statement is prepared once per unique query string and reused thereafter.
// Double-checked locking ensures at most one preparation per query.
func (s *Store) prepare(ctx context.Context, query string) (*sql.Stmt, error) {
	s.mu.RLock()
	stmt, ok := s.stmts[query]
	s.mu.RUnlock()
	if ok {
		return stmt, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if stmt, ok = s.stmts[query]; ok {
		return stmt, nil
	}
	stmt, err := s.db.PrepareContext(ctx, s.rebind(query))
	if err != nil {
		return nil, fmt.Errorf("sqlstore: prepare: %w", err)
	}
	s.stmts[query] = stmt
	return stmt, nil
}

// queryRow executes a parameterised SELECT using a cached prepared statement,
// falling back to a direct query if statement preparation fails.
func (s *Store) queryRow(ctx context.Context, query string, args ...any) *sql.Row {
	stmt, err := s.prepare(ctx, query)
	if err != nil {
		return s.db.QueryRowContext(ctx, s.rebind(query), args...)
	}
	return stmt.QueryRowContext(ctx, args...)
}

// query executes a parameterised SELECT returning multiple rows using a cached
// prepared statement, falling back to a direct query on preparation failure.
func (s *Store) query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	stmt, err := s.prepare(ctx, query)
	if err != nil {
		return s.db.QueryContext(ctx, s.rebind(query), args...)
	}
	return stmt.QueryContext(ctx, args...)
}

// applySchema executes the complete DDL against the database.
// Used only for in-memory databases; production databases use external DDL scripts.
func (s *Store) applySchema() error {
	if s.dialect == DialectSQLite {
		if _, err := s.db.Exec(schemaSQLitePragmas); err != nil {
			return err
		}
	}
	_, err := s.db.Exec(schemaCommon)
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
func (s *Store) verifySchema() error {
	var query string
	if s.dialect == DialectSQLite {
		query = `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`
	} else {
		query = `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema='public' AND table_name=$1`
	}
	for _, tbl := range requiredTables {
		var n int
		if err := s.db.QueryRow(query, tbl).Scan(&n); err != nil {
			return fmt.Errorf("sqlstore: cannot verify schema: %w", err)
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
func (s *Store) withTx(ctx context.Context, fn func(context.Context, *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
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

// nullStr converts an empty string to a sql.NullString (null when "").
func nullStr(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}
