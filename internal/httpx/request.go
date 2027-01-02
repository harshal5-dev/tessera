package httpx

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode/utf8"
)

func acceptsJSON(h http.Header) bool {
	types := h.Values("Content-Type")
	if len(types) != 1 {
		return false
	}

	media, params, err := mime.ParseMediaType(types[0])
	if err != nil {
		return false
	}

	if cs, ok := params["charset"]; ok && !strings.EqualFold(cs, "utf-8") {
		return false
	}
	enc := h.Values("Content-Encoding")
	if len(enc) > 1 || (len(enc) == 1 && !strings.EqualFold(strings.TrimSpace(enc[0]), "identity")) {
		return false
	}

	sub, ok := strings.CutPrefix(media, "application/")
	return ok && (sub == "json" || (len(sub) > 5 && strings.HasSuffix(sub, "+json") && !strings.Contains(sub, "*")))
}

func ReadJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	return ReadJSONLimit(w, r, dst, MaxJSONBytes)
}

func ReadJSONLimit(w http.ResponseWriter, r *http.Request, dst any, limit int64) error {
	if !acceptsJSON(r.Header) {
		return errMedia
	}

	data, err := readBody(w, r, limit)
	if err != nil {
		return err
	}
	data = bytes.Trim(data, " \t\r\n")
	if len(data) == 0 || data[0] != '{' || !utf8.Valid(data) {
		return errBadJSON
	}

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if _, badTarget := err.(*json.InvalidUnmarshalError); badTarget {
			return err
		}
		return errBadJSON
	}
	if err := dec.Decode(new(json.RawMessage)); err != io.EOF {
		return errBadJSON
	}

	return nil
}
