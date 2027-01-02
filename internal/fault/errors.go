package fault

import "errors"

var ErrSlugTaken = errors.New("workspace slug taken")

type Fields map[string]string

func (f Fields) Error() string {
	return "validation failed"
}
