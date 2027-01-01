package store

import "github.com/jackc/pgx/v5/pgtype"

type Profile struct {
	ID       pgtype.UUID
	Email    string
	FullName string
}
