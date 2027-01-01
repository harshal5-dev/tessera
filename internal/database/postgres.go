package database

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, errors.New("database: invalid DATABASE_URL")
	}

	cfg.MaxConns = 4
	cfg.ConnConfig.ConnectTimeout = 3 * time.Second
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		var role string
		var privileged bool

		err := conn.QueryRow(ctx, `
			SELECT rolname, rolsuper OR rolbypassrls
			FROM pg_roles
			WHERE rolname = current_user
		`).Scan(&role, &privileged)
		if err != nil {
			return errors.New("database: cannot verify role")
		}

		if role != "tessera_app" || privileged {
			return errors.New("database: invalid runtime role")
		}

		return nil
	}

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("database: cannot create pool")
	}

	return pool, nil
}

func Ping(parent context.Context, pool *pgxpool.Pool) error {
	ctx, cancel := context.WithTimeout(parent, time.Second)
	defer cancel()

	return pool.Ping(ctx)
}
