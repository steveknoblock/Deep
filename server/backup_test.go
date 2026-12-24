package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/steveknoblock/Deep/internal/hatcheckclient"
	"github.com/steveknoblock/Deep/internal/notebook"
)

// backupHatcheck serves a fixed log and fixed name lists for user u1.
func backupHatcheck(t *testing.T, log []string, names map[string]string) *notebook.Service {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/whoami":
			io.WriteString(w, `{"user_id":"u1"}`)
		case "/bulk/log":
			w.Header().Set("X-Hatcheck-Next", "20")
			w.Header().Set("X-Hatcheck-Total", "30")
			io.WriteString(w, strings.Join(log, "\n")+"\n")
		case "/names":
			body, ok := names[req.URL.Query().Get("namespace")]
			if !ok {
				body = "[]"
			}
			io.WriteString(w, body)
		case "/bulk/objects":
			io.WriteString(w, `{"hash":"h1","found":true,"content":""}`+"\n"+`{"hash":"h2","found":false,"deferred":true}`+"\n")
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(srv.Close)
	return notebook.NewService(hatcheckclient.New(srv.URL))
}

func backupGet(t *testing.T, svc *notebook.Service, path string) notebook.BackupPage {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer session")
	rec := httptest.NewRecorder()
	backupLogHandler(svc).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var page notebook.BackupPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	return page
}

func stashEntry(hash, extra string) string {
	return `{"op":"stash","created":"2020-01-02T03:04:05.123456789Z"` + extra + `,"payload":{"hash":"` + hash + `"}}`
}

func nameEntry(label, hash string) string {
	return `{"op":"name-create","created":"2020-01-02T03:04:05Z","payload":{"label":"` + label + `","hash":"` + hash + `"}}`
}

func TestBackupKeepsOnlyTheUsersOwnContent(t *testing.T) {
	svc := backupHatcheck(t, []string{
		stashEntry("mine", `,"owner":"u1"`),
		stashEntry("ownerless", ""),
		stashEntry("theirs", `,"owner":"u2"`),
		stashEntry("imported", `,"owner":"u1","origin":"alice"`),
		`{"op":"capability","created":"2020-01-02T03:04:05Z","owner":"u1","payload":{"hash":"secret"}}`,
	}, nil)
	page := backupGet(t, svc, "/backup/log")

	var got []string
	for _, e := range page.Entries {
		got = append(got, e.Hash)
	}
	if strings.Join(got, ",") != "mine,ownerless" {
		t.Errorf("kept %v", got)
	}
	if page.User != "u1" || page.Next != 20 || page.Total != 30 {
		t.Errorf("page: %+v", page)
	}
}

// A restore recognises an entry by its date and payload bytes.
func TestBackupLineKeepsDateAndPayloadBytes(t *testing.T) {
	payload := `{"hash":"h","to":"r&d\u003c<x>:true"}`
	svc := backupHatcheck(t, []string{
		`{"op":"relation","created":"2020-01-02T03:04:05.100000001Z","owner":"u1","payload":` + payload + `}`,
	}, nil)
	line := backupGet(t, svc, "/backup/log").Entries[0].Line

	want := `{"kind":"entry","entry":{"op":"relation","created":"2020-01-02T03:04:05.100000001Z","owner":"u1","payload":` + payload + `}}`
	if line != want {
		t.Errorf("line\n got %s\nwant %s", line, want)
	}
}

func TestBackupMovesOldNotebookNamesUnderTheUser(t *testing.T) {
	svc := backupHatcheck(t, []string{
		nameEntry("u1/deep/notebook/own", "a"),
		nameEntry("deep/notebook/own", "stale"),
		nameEntry("deep/notebook/shared", "b"),
		nameEntry("notebook/shared", "stale2"),
		nameEntry("notebook/oldest", "c"),
		nameEntry("elsewhere/thing", "d"),
	}, map[string]string{
		"u1/deep/notebook": `[{"label":"own","hash":"a"}]`,
		"deep/notebook":    `[{"label":"own","hash":"stale"},{"label":"shared","hash":"b"}]`,
	})
	page := backupGet(t, svc, "/backup/log")

	var got []string
	for _, e := range page.Entries {
		got = append(got, e.Label+"="+e.Hash)
		if !strings.Contains(e.Line, `"label":"`+e.Label+`"`) {
			t.Errorf("line does not carry the new name: %s", e.Line)
		}
	}
	want := "u1/deep/notebook/own=a,u1/deep/notebook/shared=b,u1/deep/notebook/oldest=c"
	if strings.Join(got, ",") != want {
		t.Errorf("names %v", got)
	}
	if page.LeftOut != 1 {
		t.Errorf("left out %d, want 1", page.LeftOut)
	}
}

func TestBackupObjects(t *testing.T) {
	svc := backupHatcheck(t, nil, nil)
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/backup/objects", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer session")
		rec := httptest.NewRecorder()
		backupObjectsHandler(svc).ServeHTTP(rec, req)
		return rec
	}
	rec := post(`{"hashes":["h1","h2"]}`)
	// An empty object still carries its content field.
	for _, want := range []string{`"hash":"h1","found":true,"content":""`, `"deferred":true`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("missing %s in %s", want, rec.Body)
		}
	}
	if rec := post(`{"hashes":[]}`); rec.Code != http.StatusBadRequest {
		t.Errorf("empty batch: status %d", rec.Code)
	}
}

func TestRestorePreviewsUnlessToldToApply(t *testing.T) {
	var query url.Values
	var sent string
	status, reply := http.StatusOK, `{"dry_run":true}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		query = req.URL.Query()
		body, _ := io.ReadAll(req.Body)
		sent = string(body)
		w.WriteHeader(status)
		io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	svc := notebook.NewService(hatcheckclient.New(srv.URL))
	post := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader("the batch\n"))
		req.Header.Set("Authorization", "Bearer session")
		rec := httptest.NewRecorder()
		restoreHandler(svc).ServeHTTP(rec, req)
		return rec
	}

	post("/backup/restore")
	if query.Get("dry_run") != "1" || sent != "the batch\n" {
		t.Errorf("preview: query %v, body %q", query, sent)
	}
	if got := strings.Join(query["continues"], ","); got != "deep:supersedes,supersedes" {
		t.Errorf("continues: %s", got)
	}
	if got := strings.Join(query["toggles"], ","); got != "deep:archived-in,deep:archived,archived" {
		t.Errorf("toggles: %s", got)
	}

	post("/backup/restore?apply=1")
	if query.Has("dry_run") {
		t.Errorf("apply was sent as a preview: %v", query)
	}

	status, reply = http.StatusForbidden, "this backup belongs to a different account\n"
	rec := post("/backup/restore")
	if rec.Code != http.StatusForbidden || rec.Body.String() != reply {
		t.Errorf("wrong account: %d %q", rec.Code, rec.Body)
	}
}
