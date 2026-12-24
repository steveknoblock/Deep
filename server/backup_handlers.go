package main

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/steveknoblock/Deep/internal/hatcheckclient"
	"github.com/steveknoblock/Deep/internal/notebook"
)

// backupLogHandler handles GET /backup/log?after=N — one page of the signed-in
// user's own log entries, for the backup file.
func backupLogHandler(svc *notebook.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		auth, ok := authFromRequest(req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing or malformed Authorization header")
			return
		}
		after := 0
		if v := req.URL.Query().Get("after"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				writeError(w, http.StatusBadRequest, "after must be a whole number, 0 or more")
				return
			}
			after = n
		}
		page, err := svc.BackupLog(req.Context(), auth, after)
		if err != nil {
			writeUpstreamError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, page)
	}
}

// backupObjectsHandler handles POST /backup/objects — the content of a batch
// of hashes. Body: {"hashes":[...]}.
func backupObjectsHandler(svc *notebook.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		auth, ok := authFromRequest(req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing or malformed Authorization header")
			return
		}
		var body struct {
			Hashes []string `json:"hashes"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, req.Body, 64<<10)).Decode(&body); err != nil {
			writeError(w, http.StatusBadRequest, "body must be JSON: {\"hashes\":[...]}")
			return
		}
		if len(body.Hashes) == 0 || len(body.Hashes) > hatcheckclient.MaxBulkObjects {
			writeError(w, http.StatusBadRequest, "send between 1 and "+strconv.Itoa(hatcheckclient.MaxBulkObjects)+" hashes")
			return
		}
		objects, err := svc.BackupObjects(req.Context(), auth, body.Hashes)
		if err != nil {
			writeUpstreamError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"objects": objects})
	}
}
