package httpx

import (
	"errors"
	"net/http"
	"tessera/internal/fault"
)

var (
	errBadJSON = errors.New("invalid request body")
	errTooBig  = errors.New("body exceeds limit")
	errMedia   = errors.New("unsupported media type")
)

type problem struct {
	Code      string       `json:"code"`
	Message   string       `json:"message"`
	Details   fault.Fields `json:"details"`
	RequestID string       `json:"requestId"`
}

func classify(err error) (int, problem) {
	p := problem{Details: fault.Fields{}}
	var fields fault.Fields

	switch {
	case errors.Is(err, errTooBig):
		p.Code = "body_too_large"
		p.Message = "Request body exceeds the limit."
		return http.StatusRequestEntityTooLarge, p
	case errors.Is(err, errMedia):
		p.Code = "unsupported_media_type"
		p.Message = "Send a JSON request body."
		return http.StatusUnsupportedMediaType, p
	case errors.Is(err, errBadJSON):
		p.Code = "invalid_json"
		p.Message = "Send one valid JSON object."
		return http.StatusBadRequest, p
	case errors.Is(err, fault.ErrSlugTaken):
		p.Code = "workspace_slug_taken"
		p.Message = "This workspace slug is already taken."
		return http.StatusConflict, p
	case errors.As(err, &fields) && len(fields) > 0:
		p.Code = "validation_failed"
		p.Message = "Check the highlighted fields."
		p.Details = fields
		return http.StatusUnprocessableEntity, p
	default:
		p.Code = "internal_error"
		p.Message = "Something went wrong."
		return http.StatusInternalServerError, p
	}
}
