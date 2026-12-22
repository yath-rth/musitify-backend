package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// dbtx is the query surface shared by *pgxpool.Pool and pgx.Tx, used by
// both the auth methods and Library.
type dbtx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults
	Begin(ctx context.Context) (pgx.Tx, error)
}

var (
	_ dbtx = (*pgxpool.Pool)(nil)
	_ dbtx = pgx.Tx(nil)
)

// Postgres owns the connection pool and implements AuthRepository.
// The library Repository is (*Postgres).Library() (library.go).
type Postgres struct {
	pool *pgxpool.Pool
	db   dbtx
}

var _ AuthRepository = (*Postgres)(nil)

// Open connects to Postgres and verifies the connection.
func Open(ctx context.Context, databaseURL string) (*Postgres, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("store: connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: ping: %w", err)
	}
	return &Postgres{pool: pool, db: pool}, nil
}

// Close closes the connection pool.
func (p *Postgres) Close() { p.pool.Close() }

// Migrate applies all pending goose migrations embedded in the binary.
func (p *Postgres) Migrate(ctx context.Context) error {
	fsys, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return err
	}
	db := stdlib.OpenDBFromPool(p.pool)
	defer func(db *sql.DB) { _ = db.Close() }(db)

	// The session locker takes a Postgres advisory lock on a dedicated
	// connection for the whole run, so concurrent Migrate calls (several
	// processes on a fresh database) serialize instead of racing. Waiters
	// poll every second for up to 5 minutes (goose's default polls every 5s).
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 300))
	if err != nil {
		return fmt.Errorf("store: goose locker: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, fsys, goose.WithSessionLocker(locker))
	if err != nil {
		return fmt.Errorf("store: goose: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("store: migrate: %w", err)
	}
	return nil
}

// wrap adds context to err and maps unique violations to ErrDuplicate.
func wrap(op string, err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return fmt.Errorf("store: %s: %w: %s", op, ErrDuplicate, pgErr.Detail)
	}
	return fmt.Errorf("store: %s: %w", op, err)
}

// getOne runs a single-row query and scans it; returns (nil, nil) when no
// row matches.
func getOne[T any](ctx context.Context, q dbtx, op string, scan func(pgx.Row, *T) error, sql string, args ...any) (*T, error) {
	var v T
	err := scan(q.QueryRow(ctx, sql, args...), &v)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, wrap(op, err)
	}
	return &v, nil
}

// list runs a query and scans every row; never returns a nil slice on success.
func list[T any](ctx context.Context, q dbtx, op string, scan func(pgx.Row, *T) error, sql string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, wrap(op, err)
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, wrap(op, err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, wrap(op, err)
	}
	return out, nil
}

func (p *Postgres) exec(ctx context.Context, op, sql string, args ...any) error {
	_, err := p.db.Exec(ctx, sql, args...)
	return wrap(op, err)
}
