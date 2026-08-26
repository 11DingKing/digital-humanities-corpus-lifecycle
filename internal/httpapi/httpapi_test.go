package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/audit"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/clock"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/httpapi"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/service"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/storage/sqlite"
)

type apiEnv struct {
	t        *testing.T
	handler  http.Handler
	store    *sqlite.Store
	identity *service.IdentityService
	tokens   map[domain.Role]string
}

func newAPIEnv(t *testing.T) *apiEnv {
	t.Helper()
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	c := clock.NewManual(time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC))
	identity := service.NewIdentity(store, c, time.Hour)
	tokens := map[domain.Role]string{}
	for _, entry := range []struct {
		role  domain.Role
		email string
	}{{domain.RoleArchivist, "archive@api.test"}, {domain.RoleResearcher, "research@api.test"}, {domain.RoleAnnotator, "annotator@api.test"}, {domain.RoleEthicsReviewer, "ethics@api.test"}} {
		if _, err = identity.Register(ctx, entry.email, string(entry.role), "correct-horse-battery", entry.role); err != nil {
			t.Fatal(err)
		}
		login, err := identity.Login(ctx, entry.email, "correct-horse-battery")
		if err != nil {
			t.Fatal(err)
		}
		tokens[entry.role] = login.Token
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := httpapi.New(store, identity, service.NewCollection(store, c), service.NewAnnotation(store, c), service.NewAnalysis(store, c, 3), audit.New(store), logger).Handler()
	e := &apiEnv{t: t, handler: handler, store: store, identity: identity, tokens: tokens}
	t.Cleanup(func() { _ = store.Close() })
	return e
}
func (e *apiEnv) request(method, path string, role domain.Role, body any, requestID string) *http.Response {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, "http://corpus.test"+path, reader)
	if role != "" {
		req.Header.Set("Authorization", "Bearer "+e.tokens[role])
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if requestID != "" {
		req.Header.Set("X-Request-ID", requestID)
	}
	recorder := httptest.NewRecorder()
	e.handler.ServeHTTP(recorder, req)
	return recorder.Result()
}
func (e *apiEnv) raw(method, path, body, authorization, requestID string) *http.Response {
	e.t.Helper()
	req := httptest.NewRequest(method, "http://corpus.test"+path, strings.NewReader(body))
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	if requestID != "" {
		req.Header.Set("X-Request-ID", requestID)
	}
	recorder := httptest.NewRecorder()
	e.handler.ServeHTTP(recorder, req)
	return recorder.Result()
}
func decodeBody(t *testing.T, resp *http.Response, target any) {
	t.Helper()
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(target); err != nil {
		t.Fatalf("decode status %d: %v", resp.StatusCode, err)
	}
}

func TestHealthAndReadiness(t *testing.T) {
	e := newAPIEnv(t)
	for _, path := range []string{"/healthz", "/readyz"} {
		resp := e.request("GET", path, "", nil, "health-request")
		if resp.StatusCode != 200 {
			t.Fatalf("%s status %d", path, resp.StatusCode)
		}
		if resp.Header.Get("X-Request-ID") != "health-request" {
			t.Fatalf("request id not echoed")
		}
		var body map[string]string
		decodeBody(t, resp, &body)
		if body["status"] == "" {
			t.Fatalf("missing status from %s", path)
		}
	}
}

func TestLoginContractAndLogoutRevocation(t *testing.T) {
	e := newAPIEnv(t)
	resp := e.request("POST", "/v1/login", "", map[string]any{"email": "research@api.test", "password": "correct-horse-battery"}, "login-request")
	if resp.StatusCode != 200 {
		t.Fatalf("login status %d", resp.StatusCode)
	}
	var login struct {
		Token string `json:"token"`
		User  struct {
			Email        string `json:"Email"`
			PasswordHash string `json:"PasswordHash"`
		} `json:"user"`
	}
	decodeBody(t, resp, &login)
	if login.Token == "" {
		t.Fatal("token absent")
	}
	if strings.Contains(login.User.PasswordHash, "$") {
		t.Fatal("password hash exposed")
	}
	resp = e.raw("POST", "/v1/logout", "", "Bearer "+login.Token, "logout")
	resp.Body.Close()
	if resp.StatusCode != 204 {
		t.Fatalf("logout status %d", resp.StatusCode)
	}
	resp = e.raw("POST", "/v1/logout", "", "Bearer "+login.Token, "logout-again")
	if resp.StatusCode != 401 {
		t.Fatalf("revoked token status %d", resp.StatusCode)
	}
	var failure struct {
		Error struct {
			Code      string `json:"code"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	decodeBody(t, resp, &failure)
	if failure.Error.Code != "unauthenticated" {
		t.Fatalf("unexpected error %+v", failure)
	}
}

func TestAuthenticationErrorsUseStableEnvelope(t *testing.T) {
	e := newAPIEnv(t)
	for _, header := range []string{"", "Basic abc", "Bearer invalid"} {
		resp := e.raw("POST", "/v1/batches", `{}`, header, "auth-failure")
		if resp.StatusCode != 401 {
			t.Fatalf("header %q status %d", header, resp.StatusCode)
		}
		var body map[string]map[string]any
		decodeBody(t, resp, &body)
		if body["error"]["code"] != "unauthenticated" || body["error"]["request_id"] != "auth-failure" {
			t.Fatalf("unstable envelope %+v", body)
		}
	}
}

func TestInvalidJSONAndUnknownFieldsAreRejected(t *testing.T) {
	e := newAPIEnv(t)
	cases := []string{`{"email":`, `{"email":"research@api.test","password":"correct-horse-battery","extra":true}`, `{"email":"research@api.test","password":"correct-horse-battery"}{}`}
	for _, raw := range cases {
		resp := e.raw("POST", "/v1/login", raw, "", "invalid-json")
		if resp.StatusCode != 400 {
			t.Fatalf("raw %q status %d", raw, resp.StatusCode)
		}
		var body map[string]map[string]any
		decodeBody(t, resp, &body)
		if body["error"]["code"] != "invalid_argument" {
			t.Fatalf("wrong code %+v", body)
		}
	}
}

func TestBatchHTTPAuthorizationValidationAndOptimisticConflict(t *testing.T) {
	e := newAPIEnv(t)
	payload := map[string]any{"code": "HTTP-1", "title": "HTTP Batch", "region": "Balkans", "annotation_quota": 2, "research_deadline": "2026-09-26T12:00:00Z"}
	resp := e.request("POST", "/v1/batches", domain.RoleAnnotator, payload, "forbidden-batch")
	if resp.StatusCode != 403 {
		t.Fatalf("annotator create status %d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = e.request("POST", "/v1/batches", domain.RoleArchivist, payload, "create-batch")
	if resp.StatusCode != 201 {
		t.Fatalf("archivist create status %d", resp.StatusCode)
	}
	var batch domain.CollectionBatch
	decodeBody(t, resp, &batch)
	if batch.ID < 1 || batch.Version != 1 {
		t.Fatalf("unexpected batch %+v", batch)
	}
	resp = e.request("POST", "/v1/batches/"+itoa(batch.ID)+"/open", domain.RoleArchivist, map[string]any{"version": 1}, "open-batch")
	if resp.StatusCode != 204 {
		t.Fatalf("open status %d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = e.request("POST", "/v1/batches/"+itoa(batch.ID)+"/open", domain.RoleArchivist, map[string]any{"version": 1}, "stale-open")
	if resp.StatusCode != 409 {
		t.Fatalf("stale status %d", resp.StatusCode)
	}
	var conflict map[string]map[string]any
	decodeBody(t, resp, &conflict)
	if conflict["error"]["code"] != "conflict" {
		t.Fatalf("unexpected conflict %+v", conflict)
	}
	resp = e.request("GET", "/v1/batches/"+itoa(batch.ID), domain.RoleResearcher, nil, "get-batch")
	if resp.StatusCode != 200 {
		t.Fatalf("get status %d", resp.StatusCode)
	}
	var got domain.CollectionBatch
	decodeBody(t, resp, &got)
	if got.Status != domain.BatchOpen || got.Version != 2 {
		t.Fatalf("unexpected retrieved batch %+v", got)
	}
}

func TestMaterialImportHTTPIdempotency(t *testing.T) {
	e := newAPIEnv(t)
	batchPayload := map[string]any{"code": "IMPORT", "title": "Import", "region": "Caucasus", "annotation_quota": 2, "research_deadline": "2026-09-26T12:00:00Z"}
	resp := e.request("POST", "/v1/batches", domain.RoleArchivist, batchPayload, "b")
	var batch domain.CollectionBatch
	decodeBody(t, resp, &batch)
	resp = e.request("POST", "/v1/batches/"+itoa(batch.ID)+"/open", domain.RoleArchivist, map[string]any{"version": 1}, "o")
	resp.Body.Close()
	payload := map[string]any{"batch_id": batch.ID, "source_key": "source-1", "title": "Diary", "source_uri": "urn:diary:1", "checksum": "sum-1", "language": "ka"}
	resp = e.request("POST", "/v1/materials", domain.RoleArchivist, payload, "import-1")
	if resp.StatusCode != 201 {
		t.Fatalf("first import status %d", resp.StatusCode)
	}
	var first struct {
		Material domain.Material `json:"material"`
		Replayed bool            `json:"replayed"`
	}
	decodeBody(t, resp, &first)
	if first.Replayed {
		t.Fatal("first import replayed")
	}
	resp = e.request("POST", "/v1/materials", domain.RoleArchivist, payload, "import-2")
	if resp.StatusCode != 200 {
		t.Fatalf("replay status %d", resp.StatusCode)
	}
	var second struct {
		Material domain.Material `json:"material"`
		Replayed bool            `json:"replayed"`
	}
	decodeBody(t, resp, &second)
	if !second.Replayed || second.Material.ID != first.Material.ID {
		t.Fatalf("bad replay %+v", second)
	}
	payload["checksum"] = "different"
	resp = e.request("POST", "/v1/materials", domain.RoleArchivist, payload, "import-conflict")
	if resp.StatusCode != 409 {
		t.Fatalf("conflicting import status %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestPathAndTimeValidation(t *testing.T) {
	e := newAPIEnv(t)
	resp := e.request("GET", "/v1/batches/not-a-number", domain.RoleResearcher, nil, "bad-id")
	if resp.StatusCode != 400 {
		t.Fatalf("bad id status %d", resp.StatusCode)
	}
	resp.Body.Close()
	payload := map[string]any{"code": "TIME", "title": "Time", "region": "Region", "annotation_quota": 1, "research_deadline": "next month"}
	resp = e.request("POST", "/v1/batches", domain.RoleArchivist, payload, "bad-time")
	if resp.StatusCode != 400 {
		t.Fatalf("bad time status %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func itoa(value int64) string { return fmtInt(value) }
func fmtInt(value int64) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	buf := make([]byte, 0, 20)
	for value > 0 {
		buf = append(buf, byte('0'+value%10))
		value /= 10
	}
	if negative {
		buf = append(buf, '-')
	}
	for i, j := 0, len(buf)-1; i < j; i, j = i+1, j-1 {
		buf[i], buf[j] = buf[j], buf[i]
	}
	return string(buf)
}
