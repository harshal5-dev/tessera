package registration

import (
	"strings"
	"tessera/internal/fault"
	"tessera/internal/validation"
)

type Input struct {
	FullName string `json:"fullName"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (in *Input) Validate() error {
	in.FullName = strings.TrimSpace(in.FullName)
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))

	fields := fault.Fields{}
	validation.Check(fields, validation.Length(in.FullName, 1, 100), "fullName", "Use 1 to 100 characters.")
	validation.Check(fields, validation.Email(in.Email), "email", "Enter an email address.")
	validation.Check(fields, validation.Length(in.Password, 10, 128), "password", "Use 10 to 128 characters.")
	validation.Check(fields, len(in.Password) <= 512, "password", "Use at most 512 UTF-8 bytes.")

	if len(fields) > 0 {
		return fields
	}
	return nil
}
