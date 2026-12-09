package main

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/steveknoblock/Deep/internal/notebook"
)

// The three export handlers serve the browser-driven backup (see
// internal/notebook/export.go): GET /export/plan says what exists, GET
// /export/hashes?tag= lists the objects under one tag, and POST
// /export/objects returns the content of one batch of them.

// exportPlanHandler handles GET /export/plan.
func exportPlanHandler(svc *notebook.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		auth, ok := authFromRequest(req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing or malformed Authorization header")
			return
		}
		plan, err := svc.ExportPlan(req.Context(), auth)
		if err != nil {
			writeUpstreamError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, plan)
	}
}

// exportHashesHandler handles GET /export/hashes?tag=<tag>. The tag is a
// query parameter, not a path segment, so any tag Hatcheck holds can be asked
// for whatever characters it contains.
func exportHashesHandler(svc *notebook.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		auth, ok := authFromRequest(req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing or malformed Authorization header")
			return
		}
		tag := req.URL.Query().Get("tag")
		if tag == "" {
			writeError(w, http.StatusBadRequest, "tag is required")
			return
		}
		hashes, err := svc.TagHashes(req.Context(), auth, tag)
		if err != nil {
			writeUpstreamError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"tag": tag, "hashes": hashes})
	}
}

// exportObjectsHandler handles POST /export/objects. The body is
// {"hashes":[...]} with at most notebook.MaxExportBatch hashes.
func exportObjectsHandler(svc *notebook.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		auth, ok := authFromRequest(req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing or malformed Authorization header")
			return
		}
		var body struct {
			Hashes []string `json:"hashes"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 1<<20)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "body must be JSON like {\"hashes\":[...]}")
			return
		}
		objects, err := svc.ExportObjects(req.Context(), auth, body.Hashes)
		if errors.Is(err, notebook.ErrExportBatchTooLarge) {
			writeError(w, http.StatusBadRequest, "too many hashes in one batch")
			return
		}
		if err != nil {
			writeUpstreamError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"objects": objects})
	}
}
