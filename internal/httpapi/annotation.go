package httpapi

import (
	"github.com/11DingKing/digital-humanities-corpus-lifecycle/internal/service"
	"net/http"
)

func (s *Server) createAssignment(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		AnnotatorID int64  `json:"annotator_id"`
		Layer       string `json:"layer"`
		DueAt       string `json:"due_at"`
	}
	if !decode(w, r, &req) {
		return
	}
	due, err := parseTimeValue(req.DueAt)
	if err != nil {
		writeError(w, r, err)
		return
	}
	a, err := s.annotations.Assign(r.Context(), principal(r), id, req.AnnotatorID, req.Layer, due)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, 201, a)
}
func (s *Server) submitAnnotations(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Version     int64                     `json:"version"`
		Annotations []service.AnnotationInput `json:"annotations"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.annotations.Submit(r.Context(), principal(r), id, req.Version, req.Annotations); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(204)
}
func (s *Server) reviewAssignment(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Version   int64  `json:"version"`
		Decision  string `json:"decision"`
		Rationale string `json:"rationale"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.annotations.Review(r.Context(), principal(r), id, req.Version, req.Decision, req.Rationale); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(204)
}
