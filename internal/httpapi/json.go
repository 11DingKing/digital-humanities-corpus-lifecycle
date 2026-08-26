package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/middleware"
)

type errorBody struct {
	Error struct {
		Code      apperr.Code `json:"code"`
		Message   string      `json:"message"`
		RequestID string      `json:"request_id"`
	} `json:"error"`
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		writeError(w, r, apperr.Wrap(apperr.CodeInvalid, "invalid JSON request", err))
		return false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, r, apperr.New(apperr.CodeInvalid, "request must contain one JSON value"))
		return false
	}
	return true
}
func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	status := map[apperr.Code]int{apperr.CodeInvalid: 400, apperr.CodeUnauthenticated: 401, apperr.CodeForbidden: 403, apperr.CodeNotFound: 404, apperr.CodeConflict: 409, apperr.CodeExpired: 410, apperr.CodeUnavailable: 503}[apperr.CodeOf(err)]
	if status == 0 {
		status = 500
	}
	var body errorBody
	body.Error.Code = apperr.CodeOf(err)
	body.Error.Message = apperr.MessageOf(err)
	body.Error.RequestID = middleware.RequestID(r)
	writeJSON(w, status, body)
}
