package httpapi

import (
	"net/http"
)

func (s *Server) createBatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code             string `json:"code"`
		Title            string `json:"title"`
		Region           string `json:"region"`
		AnnotationQuota  int    `json:"annotation_quota"`
		ResearchDeadline string `json:"research_deadline"`
	}
	if !decode(w, r, &req) {
		return
	}
	deadline, err := parseTimeValue(req.ResearchDeadline)
	if err != nil {
		writeError(w, r, err)
		return
	}
	batch, err := s.collections.CreateBatch(r.Context(), principal(r), req.Code, req.Title, req.Region, req.AnnotationQuota, deadline)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, 201, batch)
}
func (s *Server) getBatch(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	batch, err := s.collections.GetBatch(r.Context(), principal(r), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, 200, batch)
}
func (s *Server) openBatch(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Version int64 `json:"version"`
	}
	if !decode(w, r, &req) {
		return
	}
	if err := s.collections.OpenBatch(r.Context(), principal(r), id, req.Version); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(204)
}
func (s *Server) importMaterial(w http.ResponseWriter, r *http.Request) {
	var req struct {
		BatchID   int64  `json:"batch_id"`
		SourceKey string `json:"source_key"`
		Title     string `json:"title"`
		SourceURI string `json:"source_uri"`
		Checksum  string `json:"checksum"`
		Language  string `json:"language"`
	}
	if !decode(w, r, &req) {
		return
	}
	material, replayed, err := s.collections.ImportMaterial(r.Context(), principal(r), req.BatchID, req.SourceKey, req.Title, req.SourceURI, req.Checksum, req.Language)
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := 201
	if replayed {
		status = 200
	}
	writeJSON(w, status, map[string]any{"material": material, "replayed": replayed})
}
func (s *Server) grantRights(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Scope      string `json:"scope"`
		GrantedBy  string `json:"granted_by"`
		ValidFrom  string `json:"valid_from"`
		ValidUntil string `json:"valid_until"`
	}
	if !decode(w, r, &req) {
		return
	}
	from, err := parseTimeValue(req.ValidFrom)
	if err != nil {
		writeError(w, r, err)
		return
	}
	until, err := parseTimeValue(req.ValidUntil)
	if err != nil {
		writeError(w, r, err)
		return
	}
	grant, err := s.collections.GrantRights(r.Context(), principal(r), id, req.Scope, req.GrantedBy, from, until)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, 201, grant)
}
func (s *Server) createVersion(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		VersionNo int    `json:"version_no"`
		Content   string `json:"content"`
		ParentID  *int64 `json:"parent_id"`
	}
	if !decode(w, r, &req) {
		return
	}
	v, err := s.collections.CreateVersion(r.Context(), principal(r), id, req.VersionNo, req.Content, req.ParentID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, 201, v)
}
func (s *Server) freezeVersion(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	if err := s.collections.FreezeVersion(r.Context(), principal(r), id); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(204)
}
