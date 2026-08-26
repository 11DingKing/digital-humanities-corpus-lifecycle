package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/apperr"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/audit"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/domain"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/middleware"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/repository"
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/service"
)

type Server struct {
	store       repository.Store
	identity    *service.IdentityService
	collections *service.CollectionService
	annotations *service.AnnotationService
	analysis    *service.AnalysisService
	audit       *audit.Service
	logger      *slog.Logger
	mux         *http.ServeMux
}

func New(store repository.Store, identity *service.IdentityService, collections *service.CollectionService, annotations *service.AnnotationService, analysis *service.AnalysisService, auditService *audit.Service, logger *slog.Logger) *Server {
	s := &Server{store: store, identity: identity, collections: collections, annotations: annotations, analysis: analysis, audit: auditService, logger: logger, mux: http.NewServeMux()}
	s.routes()
	return s
}
func (s *Server) Handler() http.Handler {
	return middleware.RequestContext(s.logger, middleware.Recover(s.logger, s.mux))
}
func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.health)
	s.mux.HandleFunc("GET /readyz", s.ready)
	s.mux.HandleFunc("POST /v1/login", s.login)
	s.mux.Handle("POST /v1/logout", s.auth(http.HandlerFunc(s.logout)))
	s.mux.Handle("POST /v1/batches", s.auth(http.HandlerFunc(s.createBatch)))
	s.mux.Handle("GET /v1/batches/{id}", s.auth(http.HandlerFunc(s.getBatch)))
	s.mux.Handle("POST /v1/batches/{id}/open", s.auth(http.HandlerFunc(s.openBatch)))
	s.mux.Handle("POST /v1/materials", s.auth(http.HandlerFunc(s.importMaterial)))
	s.mux.Handle("POST /v1/materials/{id}/rights", s.auth(http.HandlerFunc(s.grantRights)))
	s.mux.Handle("POST /v1/materials/{id}/versions", s.auth(http.HandlerFunc(s.createVersion)))
	s.mux.Handle("POST /v1/versions/{id}/freeze", s.auth(http.HandlerFunc(s.freezeVersion)))
	s.mux.Handle("POST /v1/versions/{id}/assignments", s.auth(http.HandlerFunc(s.createAssignment)))
	s.mux.Handle("POST /v1/assignments/{id}/submit", s.auth(http.HandlerFunc(s.submitAnnotations)))
	s.mux.Handle("POST /v1/assignments/{id}/review", s.auth(http.HandlerFunc(s.reviewAssignment)))
	s.mux.Handle("POST /v1/versions/{id}/jobs", s.auth(http.HandlerFunc(s.queueJob)))
	s.mux.Handle("GET /v1/jobs/{id}", s.auth(http.HandlerFunc(s.getJob)))
	s.mux.Handle("POST /v1/jobs/{id}/findings", s.auth(http.HandlerFunc(s.createFinding)))
	s.mux.Handle("POST /v1/findings/{id}/publish", s.auth(http.HandlerFunc(s.publishFinding)))
	s.mux.Handle("POST /v1/materials/{id}/withdraw", s.auth(http.HandlerFunc(s.withdrawMaterial)))
	s.mux.Handle("GET /v1/audit/{objectType}/{id}", s.auth(http.HandlerFunc(s.listAudit)))
}
func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := strings.TrimSpace(r.Header.Get("Authorization"))
		if !strings.HasPrefix(raw, "Bearer ") {
			writeError(w, r, serviceAuthError())
			return
		}
		p, err := s.identity.Authenticate(r.Context(), strings.TrimSpace(strings.TrimPrefix(raw, "Bearer ")))
		if err != nil {
			writeError(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(middleware.WithPrincipal(r.Context(), p)))
	})
}
func principal(r *http.Request) domain.Principal { p, _ := middleware.Principal(r.Context()); return p }
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]string{"status": "alive"})
}
func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Ping(r.Context()); err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "ready"})
}
func serviceAuthError() error {
	return apperr.New(apperr.CodeUnauthenticated, "bearer token is required")
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decode(w, r, &req) {
		return
	}
	result, err := s.identity.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, 200, result)
}
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if err := s.identity.Logout(r.Context(), principal(r)); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func parseID(w http.ResponseWriter, r *http.Request, key string) (int64, bool) {
	return parseInt64(w, r, r.PathValue(key), key)
}
func contextOrBackground(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}
