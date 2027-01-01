package store_test

import (
	"context"
	"errors"
	"os"
	"tessera/internal/database"
	"tessera/internal/store"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestProfileTransaction(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL for local PostgreSQL")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()

	pool, err := database.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	st := store.New(pool)
	var id pgtype.UUID

	if err := id.Scan("73a319b9-b5e3-4c50-85c9-dd2129417a02"); err != nil {
		t.Fatal(err)
	}

	const email = "profile-04h@example.test"
	rollback := errors.New("intentional rollback")
	err = st.WithUserTx(ctx, id, func(ut *store.UserTx) error {
		got, err := ut.Create(ctx, email, "Ada")
		if err != nil {
			return err
		}

		if got != id {
			return errors.New("unexpected inserted ID")
		}
		if err := ut.Rename(ctx, "Ada L"); err != nil {
			return err
		}

		p, err := ut.Profile(ctx)
		if err != nil {
			return err
		}
		if p.ID != id || p.Email != email || p.FullName != "Ada L" {
			return errors.New("unexpected profile")
		}

		return rollback
	})

	if !errors.Is(err, rollback) {
		t.Fatalf("expected deliberate rollback, got %v", err)
	}

	err = st.WithUserTx(ctx, id, func(ut *store.UserTx) error {
		_, err := ut.Profile(ctx)
		return err
	})

	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("expected absent profile, got %v", err)
	}
}
