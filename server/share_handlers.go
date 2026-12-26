package main

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/steveknoblock/Deep/internal/hatcheckclient"
	"github.com/steveknoblock/Deep/internal/notebook"
)

// shareHandler handles GET /share/{tag} — the share file for one notebook.
func shareHandler(svc *notebook.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		auth, ok := authFromRequest(req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing or malformed Authorization header")
			return
		}
		file, err := svc.ShareFile(req.Context(), auth, req.PathValue("tag"))
		switch {
		case errors.Is(err, notebook.ErrNoDocument):
			writeError(w, http.StatusConflict, err.Error())
		case err != nil:
			writeUpstreamError(w, err)
		default:
			w.Header().Set("Content-Type", "application/x-ndjson")
			w.Write(file)
		}
	}
}

// importHandler handles POST /import?from=<sender> — one batch of a share
// file. It only previews unless the request says apply=1.
func importHandler(svc *notebook.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		auth, ok := authFromRequest(req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing or malformed Authorization header")
			return
		}
		batch, err := io.ReadAll(http.MaxBytesReader(w, req.Body, maxRestoreBatch))
		if err != nil {
			writeError(w, http.StatusBadRequest, "could not read the batch (too large?)")
			return
		}
		q := req.URL.Query()
		report, err := svc.Import(req.Context(), auth, q.Get("from"), batch, q.Get("apply") == "1")
		if err != nil {
			if errors.Is(err, notebook.ErrSenderName) {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			// What Hatcheck says about the file or name is for the user to read.
			var se *hatcheckclient.StatusError
			if errors.As(err, &se) && (se.Code == http.StatusBadRequest || se.Code == http.StatusConflict) {
				writeError(w, se.Code, strings.TrimSpace(se.Body))
				return
			}
			writeUpstreamError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, report)
	}
}

// sharedHandler handles GET /shared — the notebooks shared with the user.
func sharedHandler(svc *notebook.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		auth, ok := authFromRequest(req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing or malformed Authorization header")
			return
		}
		refs, err := svc.Shared(req.Context(), auth)
		if err != nil {
			writeUpstreamError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, refs)
	}
}

// sharedNotebookHandler handles GET /shared/{from}/{tag}?offset=N.
func sharedNotebookHandler(svc *notebook.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		auth, ok := authFromRequest(req)
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing or malformed Authorization header")
			return
		}
		offset, _ := strconv.Atoi(req.URL.Query().Get("offset"))
		view, err := svc.SharedNotebook(req.Context(), auth, req.PathValue("from"), req.PathValue("tag"), offset)
		switch {
		case errors.Is(err, notebook.ErrNotShared):
			writeError(w, http.StatusNotFound, err.Error())
		case err != nil:
			writeUpstreamError(w, err)
		default:
			writeJSON(w, http.StatusOK, view)
		}
	}
}
