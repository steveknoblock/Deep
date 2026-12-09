package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/steveknoblock/Deep/internal/hatcheckclient"
	"github.com/steveknoblock/Deep/internal/notebook"
)

// exportHatcheck is a tiny Hatcheck for the export endpoints: two tags (one
// with no notebook), a current and a legacy document name, and relations
// under several predicates.
type exportHatcheck struct {
	rejectSession bool // answer every /fetch with 401
	broken        string
}

func (f *exportHatcheck) handler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	switch r.URL.Path {
	case "/tags":
		json.NewEncoder(w).Encode([]string{"zeta", "alpha"}) // unsorted on purpose
	case "/names":
		switch q.Get("namespace") {
		case notebook.Namespace:
			json.NewEncoder(w).Encode([]map[string]string{{"label": "alpha", "hash": "docA2"}})
		case notebook.LegacyNamespace:
			json.NewEncoder(w).Encode([]map[string]string{{"label": "zeta", "hash": "docZ1"}})
		default:
			json.NewEncoder(w).Encode([]any{})
		}
	case "/relations":
		rels := map[string][]hatcheckclient.Relation{
			notebook.RelSupersedes: {{From: "docA2", Rel: notebook.RelSupersedes, To: "docA1"}},
			notebook.RelMergedFrom: {{From: "docA2", Rel: notebook.RelMergedFrom, To: "p1"}},
			"archived":             {{From: "p1", Rel: "archived", To: "true"}},
			notebook.RelArchivedIn: {
				{From: "p1", Rel: notebook.RelArchivedIn, To: "alpha:false"},
				{From: "p1", Rel: notebook.RelArchivedIn, To: "alpha:true"},
			},
		}[q.Get("rel")]
		if rels == nil {
			rels = []hatcheckclient.Relation{}
		}
		json.NewEncoder(w).Encode(map[string]any{"relations": rels})
	case "/query":
		if q.Get("key") == "alpha" {
			json.NewEncoder(w).Encode([]string{"p1", "p2"})
		} else {
			json.NewEncoder(w).Encode([]string{"p3"})
		}
	case "/fetch":
		if f.rejectSession {
			http.Error(w, "expired", http.StatusUnauthorized)
			return
		}
		if q.Get("hash") == f.broken {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		fmt.Fprintf(w, "content of %s", q.Get("hash"))
	case "/object-meta":
		json.NewEncoder(w).Encode(map[string]any{"kind": "text", "created": "2026-01-02T03:04:05Z", "tags": []string{"alpha"}})
	default:
		http.NotFound(w, r)
	}
}

func exportService(t *testing.T, f *exportHatcheck) *notebook.Service {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	return notebook.NewService(hatcheckclient.New(srv.URL))
}

func doExport(t *testing.T, h http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-jwt")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestExportPlanListsTagsNamesAndRelations(t *testing.T) {
	svc := exportService(t, &exportHatcheck{})
	rec := doExport(t, exportPlanHandler(svc), "GET", "/export/plan", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var plan notebook.ExportPlan
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	if strings.Join(plan.Tags, ",") != "alpha,zeta" {
		t.Errorf("tags = %v, want sorted [alpha zeta]", plan.Tags)
	}
	if len(plan.Names) != 2 || plan.Names[0].Namespace != notebook.Namespace || plan.Names[1].Namespace != notebook.LegacyNamespace {
		t.Errorf("names = %+v, want one per namespace, current first", plan.Names)
	}
	// Legacy predicates come before prefixed ones, and entries under one
	// predicate keep their log order (false then true for p1 in alpha).
	var archivedIn []string
	legacyIdx, prefixedIdx := -1, -1
	for i, r := range plan.Relations {
		if r.Rel == "archived" {
			legacyIdx = i
		}
		if r.Rel == notebook.RelArchivedIn {
			archivedIn = append(archivedIn, r.To)
			if prefixedIdx < 0 {
				prefixedIdx = i
			}
		}
	}
	if legacyIdx < 0 || legacyIdx > prefixedIdx {
		t.Errorf("legacy archived relation should precede deep:archived-in: %+v", plan.Relations)
	}
	if strings.Join(archivedIn, ",") != "alpha:false,alpha:true" {
		t.Errorf("deep:archived-in order = %v", archivedIn)
	}
	if len(plan.Relations) != 5 {
		t.Errorf("got %d relations, want 5: %+v", len(plan.Relations), plan.Relations)
	}
}

func TestExportHashesForTag(t *testing.T) {
	svc := exportService(t, &exportHatcheck{})
	rec := doExport(t, exportHashesHandler(svc), "GET", "/export/hashes?tag=alpha", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var res struct{ Hashes []string }
	json.Unmarshal(rec.Body.Bytes(), &res)
	if strings.Join(res.Hashes, ",") != "p1,p2" {
		t.Errorf("hashes = %v", res.Hashes)
	}
	if rec := doExport(t, exportHashesHandler(svc), "GET", "/export/hashes", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("missing tag: status %d, want 400", rec.Code)
	}
}

func TestExportObjectsKeepsOrderAndMetadata(t *testing.T) {
	svc := exportService(t, &exportHatcheck{broken: "p2"})
	rec := doExport(t, exportObjectsHandler(svc), "POST", "/export/objects", `{"hashes":["p3","p2","p1"]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var res struct{ Objects []notebook.ExportObject }
	json.Unmarshal(rec.Body.Bytes(), &res)
	if len(res.Objects) != 3 || res.Objects[0].Hash != "p3" || res.Objects[2].Hash != "p1" {
		t.Fatalf("order wrong: %+v", res.Objects)
	}
	o := res.Objects[2]
	if o.Content != "content of p1" || o.Created != "2026-01-02T03:04:05Z" || len(o.Tags) != 1 {
		t.Errorf("metadata missing: %+v", o)
	}
	if !res.Objects[1].Failed {
		t.Errorf("unreadable object should be marked failed, not drop the batch: %+v", res.Objects[1])
	}
}

func TestExportObjectsRejectsOversizedBatch(t *testing.T) {
	svc := exportService(t, &exportHatcheck{})
	hashes := make([]string, notebook.MaxExportBatch+1)
	for i := range hashes {
		hashes[i] = fmt.Sprintf("h%d", i)
	}
	body, _ := json.Marshal(map[string]any{"hashes": hashes})
	if rec := doExport(t, exportObjectsHandler(svc), "POST", "/export/objects", string(body)); rec.Code != http.StatusBadRequest {
		t.Errorf("status %d, want 400", rec.Code)
	}
	if rec := doExport(t, exportObjectsHandler(svc), "POST", "/export/objects", `not json`); rec.Code != http.StatusBadRequest {
		t.Errorf("bad JSON: status %d, want 400", rec.Code)
	}
}

// An expired session must reach the browser as a 401, not as a batch of
// "failed" objects that the backup would quietly keep.
func TestExportObjectsPassesThroughExpiredSession(t *testing.T) {
	svc := exportService(t, &exportHatcheck{rejectSession: true})
	rec := doExport(t, exportObjectsHandler(svc), "POST", "/export/objects", `{"hashes":["p1","p2"]}`)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status %d, want 401: %s", rec.Code, rec.Body.String())
	}
}

func TestExportRequiresAuth(t *testing.T) {
	svc := exportService(t, &exportHatcheck{})
	for name, h := range map[string]http.Handler{
		"plan": exportPlanHandler(svc), "hashes": exportHashesHandler(svc), "objects": exportObjectsHandler(svc),
	} {
		req := httptest.NewRequest("GET", "/x?tag=a", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status %d, want 401", name, rec.Code)
		}
	}
}
