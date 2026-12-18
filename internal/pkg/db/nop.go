package db

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type nop struct{}

var errNop = errors.New("database is not initialized or closing")

func (n *nop) Begin(_ context.Context) (pgx.Tx, error) {
	return nil, errNop
}

func (n *nop) Exec(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errNop
}

func (n *nop) Query(_ context.Context, _ string, _ ...any) (pgx.Rows, error) {
	return nil, errNop
}

type nopRow struct{}

func (n *nopRow) Scan(_ ...any) error {
	return errNop
}

func (n *nop) QueryRow(_ context.Context, _ string, _ ...any) pgx.Row {
	return &nopRow{}
}
