package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/tern/v2/migrate"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: migrate status|up|down-one")
	}

	action := args[0]
	switch action {
	case "status", "up", "down-one":
	default:
		return errors.New("unknown migration action")
	}

	url := strings.TrimSpace(os.Getenv("MIGRATION_DATABASE_URL"))
	if url == "" {
		return errors.New("MIGRATION_DATABASE_URL is required")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return errors.New("cannot connect as migrator")
	}
	defer conn.Close(context.Background())

	var role string
	err = conn.QueryRow(ctx, "SELECT current_user").Scan(&role)
	if err != nil || role != "tessera_migrator" {
		return errors.New("expected tessera_migrator")
	}

	m, err := migrate.NewMigrator(ctx, conn, "public.schema_version")
	if err != nil {
		return fmt.Errorf("initialize Tern: %w", err)
	}

	before, err := m.GetCurrentVersion(ctx)
	if err != nil {
		return fmt.Errorf("read version: %w", err)
	}
	if action == "status" {
		fmt.Printf("version %d\n", before)
		return nil
	}

	if err := m.LoadMigrations(os.DirFS("migrations")); err != nil {
		return fmt.Errorf("load migrations: %w", err)
	}
	if action == "up" {
		err = m.Migrate(ctx)
	} else {
		if before == 0 || os.Getenv("ALLOW_LOCAL_DOWN") != "yes" {
			return errors.New("down-one blocked")
		}
		err = m.MigrateTo(ctx, before-1)
	}
	if err != nil {
		return fmt.Errorf("migration: %w", err)
	}
	after, err := m.GetCurrentVersion(ctx)
	if err != nil {
		return fmt.Errorf("verify version: %w", err)
	}

	fmt.Printf("version %d -> %d\n", before, after)
	return nil
}
