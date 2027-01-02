package middleware

import "net/http"

type response struct {
	http.ResponseWriter
	status  int
	aborted bool
}

func (w *response) WriteHeader(code int) {
	if w.status != 0 {
		return
	}

	if code < 200 && code != http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(code)
		return
	}

	w.ResponseWriter.WriteHeader(code)
	w.status = code
}

func (w *response) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}

	return w.ResponseWriter.Write(p)
}
