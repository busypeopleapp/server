package repository

import "github.com/jackc/pgx/v5"

// QWithOptionalTX returns a new TXQuerier instance with the given transaction, if provided.
func QWithOptionalTX(q TXQuerier, tx ...pgx.Tx) TXQuerier {
	if len(tx) > 0 && tx[0] != nil {
		return q.WithTx(tx[0])
	}
	return q
}
