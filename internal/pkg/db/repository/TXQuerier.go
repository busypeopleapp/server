package repository

import "github.com/jackc/pgx/v5"

// TXQuerier extends Querier with transaction support.
type TXQuerier interface {
	Querier
	WithTx(tx pgx.Tx) *Queries
}
