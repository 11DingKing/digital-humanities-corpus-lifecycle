package httpapi

import "net/http"

func (s *Server) queueJob(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Algorithm      string `json:"algorithm"`
		ParametersJSON string `json:"parameters_json"`
	}
	if !decode(w, r, &req) {
		return
	}
	job, err := s.analysis.Queue(r.Context(), principal(r), id, req.Algorithm, req.ParametersJSON)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, 201, job)
}
func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	job, err := s.analysis.Get(r.Context(), principal(r), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, 200, job)
}
func (s *Server) createFinding(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Title       string `json:"title"`
		Claim       string `json:"claim"`
		CitationKey string `json:"citation_key"`
		LineageJSON string `json:"lineage_json"`
	}
	if !decode(w, r, &req) {
		return
	}
	finding, err := s.analysis.CreateFinding(r.Context(), principal(r), id, req.Title, req.Claim, req.CitationKey, req.LineageJSON)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, 201, finding)
}
func (s *Server) publishFinding(w http.ResponseWriter, r *http.Request) {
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
	if err := s.analysis.PublishFinding(r.Context(), principal(r), id, req.Version); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(204)
}
func (s *Server) withdrawMaterial(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if !decode(w, r, &req) {
		return
	}
	count, err := s.analysis.WithdrawMaterial(r.Context(), principal(r), id, req.Reason)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]int{"withdrawn_findings": count})
}
func (s *Server) listAudit(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "id")
	if !ok {
		return
	}
	events, err := s.audit.List(r.Context(), principal(r), r.PathValue("objectType"), id, 50)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"events": events})
}
