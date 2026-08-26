package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
)

func parseInt64(w http.ResponseWriter, r *http.Request, raw, name string) (int64, bool) {
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 1 {
		writeError(w, r, apperr.New(apperr.CodeInvalid, name+" must be a positive integer"))
		return 0, false
	}
	return value, true
}
func parseTimeValue(raw string) (time.Time, error) {
	value, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, apperr.Wrap(apperr.CodeInvalid, "time must be RFC3339", err)
	}
	return value.UTC(), nil
}
