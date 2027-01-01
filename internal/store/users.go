package store

import (
	"context"
	"fmt"
	"tessera/internal/store/dbgen"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (u *UserTx) Create(ctx context.Context, email, name string) (pgtype.UUID, error) {
	id, err := dbgen.New(u.tx).CreateUser(ctx, dbgen.CreateUserParams{
		ID: u.id, Email: email, FullName: name,
	})
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("create user: %w", err)
	}

	return id, nil
}

func (u *UserTx) Rename(ctx context.Context, name string) error {
	n, err := dbgen.New(u.tx).RenameUser(ctx, dbgen.RenameUserParams{
		FullName: name, ID: u.id,
	})
	if err != nil {
		return fmt.Errorf("rename user: %w", err)
	}

	if n == 0 {
		return pgx.ErrNoRows
	}

	return nil
}

func (u *UserTx) Profile(ctx context.Context) (Profile, error) {
	row, err := dbgen.New(u.tx).GetProfile(ctx, u.id)
	if err != nil {
		return Profile{}, fmt.Errorf("get profile: %w", err)
	}

	return Profile{ID: row.ID, Email: row.Email, FullName: row.FullName}, nil
}
