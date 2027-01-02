package validation

import (
	"net/mail"
	"tessera/internal/fault"
	"unicode/utf8"
)

func Check(fields fault.Fields, ok bool, key, message string) {
	if !ok {
		if _, exists := fields[key]; !exists {
			fields[key] = message
		}
	}
}

func Length(value string, min, max int) bool {
	n := utf8.RuneCountInString(value)
	return min <= n && n <= max
}

func Email(value string) bool {
	if !Length(value, 3, 254) {
		return false
	}
	addr, err := mail.ParseAddress(value)
	return err == nil && addr.Name == "" && addr.Address == value
}
