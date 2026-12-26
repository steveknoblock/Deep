package main

import (
	"net/http"

	"github.com/steveknoblock/Deep/internal/notebook"
)

// registerRoutes wires every HTTP handler to its path. It is the single
// place routes are defined, matching Hatcheck's own registerRoutes.
func registerRoutes(mux *http.ServeMux, svc *notebook.Service, cfg Config) {
	mux.Handle("GET /notebooks", listNotebooksHandler(svc))
	mux.Handle("GET /notebook/{tag}", getNotebookHandler(svc))
	mux.Handle("POST /notebook/{tag}/document", saveDocumentHandler(svc))
	mux.Handle("POST /notebook/{tag}/posts", createPostHandler(svc))
	mux.Handle("POST /posts", createPlainPostHandler(svc))
	mux.Handle("POST /notebook/{tag}/posts/{hash}/archive", setArchivedHandler(svc, true))
	mux.Handle("POST /notebook/{tag}/posts/{hash}/unarchive", setArchivedHandler(svc, false))

	mux.Handle("GET /backup/log", backupLogHandler(svc))
	mux.Handle("POST /backup/objects", backupObjectsHandler(svc))
	mux.Handle("POST /backup/restore", restoreHandler(svc))

	mux.Handle("GET /share/{tag}", shareHandler(svc))
	mux.Handle("POST /import", importHandler(svc))
	mux.Handle("GET /shared", sharedHandler(svc))
	mux.Handle("GET /shared/{from}/{tag}", sharedNotebookHandler(svc))

	// Deep serves its own UI, same static-file pattern as Hatcheck's /ui/.
	mux.Handle("/ui/", noCache(http.StripPrefix("/ui/", http.FileServer(http.Dir(cfg.UIPath)))))
}

// noCache makes the browser check with Deep before reusing a UI file. Without
// it, a page can run new scripts beside old ones after an update.
func noCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, req)
	})
}
