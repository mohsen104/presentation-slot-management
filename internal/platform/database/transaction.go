package database

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// DBTX is the minimal database executor interface required to run queries,
// matching the shape SQLC generates for the pgx driver. Both *pgxpool.Pool
// and pgx.Tx satisfy it, allowing repositories to run identically whether
// or not they are inside a transaction.
type DBTX interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type txKey struct{}
type hooksKey struct{}
type commitHooks struct {
	mu        sync.Mutex
	callbacks []func()
}

// AfterCommit defers side effects until the owning (outermost) transaction commits.
// Callbacks must be bounded and must not use the already committed transaction.
// No callback runs on rollback; callback failure cannot undo a successful commit.
func AfterCommit(ctx context.Context, fn func()) {
	if hooks, ok := ctx.Value(hooksKey{}).(*commitHooks); ok {
		hooks.mu.Lock()
		hooks.callbacks = append(hooks.callbacks, fn)
		hooks.mu.Unlock()
		return
	}
	fn()
}
func runCommitHook(fn func()) {
	defer func() {
		if recover() != nil {
			slog.Error("after-commit callback panicked")
		}
	}()
	fn()
}

// TxManager implements the Unit of Work pattern, allowing services to run
// multiple repository operations atomically within a single transaction.
type TxManager interface {
	// WithinTx executes fn inside a database transaction. If fn returns an
	// error (or panics), the transaction is rolled back; otherwise it is
	// committed. The context passed to fn carries the active transaction
	// so repository calls made with it automatically participate in it.
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

type txManager struct {
	pool *pgxpool.Pool
}

// NewTxManager creates a new Unit of Work transaction manager.
func NewTxManager(pool *pgxpool.Pool) TxManager {
	return &txManager{pool: pool}
}

func (m *txManager) WithinTx(ctx context.Context, fn func(ctx context.Context) error) (err error) {
	if _, ok := ctx.Value(txKey{}).(pgx.Tx); ok {
		return fn(ctx)
	}
	tx, err := m.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("database: failed to begin transaction: %w", err)
	}

	hooks := &commitHooks{}
	txCtx := context.WithValue(context.WithValue(ctx, hooksKey{}, hooks), txKey{}, tx)

	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(cleanup) // Also releases the transaction after cancellation or panic.
	}()
	if err = fn(txCtx); err != nil {
		return err
	}

	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("database: failed to commit transaction: %w", err)
	}

	hooks.mu.Lock()
	callbacks := append([]func(){}, hooks.callbacks...)
	hooks.mu.Unlock()
	for _, fn := range callbacks {
		runCommitHook(fn)
	}
	return nil
}

// Executor returns the active transaction from ctx if one was started via
// TxManager.WithinTx, otherwise it returns the connection pool. Repositories
// use this to obtain the DBTX to pass into SQLC-generated Queries, so they
// transparently participate in an ambient transaction when present.
func Executor(ctx context.Context, pool *pgxpool.Pool) DBTX {
	if tx, ok := ctx.Value(txKey{}).(pgx.Tx); ok {
		return tx
	}
	return pool
}
