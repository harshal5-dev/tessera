package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type UserTx struct {
	tx pgx.Tx
	id pgtype.UUID
}

func (s *Store) WithUserTx(ctx context.Context, id pgtype.UUID, fn func(*UserTx) error) error {
	if !id.Valid {
		return errors.New("store: missing user ID")
	}

	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		const scope = `
			SELECT 
					set_config('app.current_user_id', $1, true),
					set_config('app.current_workspace_id', '', true)
		`

		if _, err := tx.Exec(ctx, scope, id.String()); err != nil {
			return fmt.Errorf("set user scope: %w", err)
		}

		return fn(&UserTx{tx: tx, id: id})
	})
}
