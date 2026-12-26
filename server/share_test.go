package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/steveknoblock/Deep/internal/hatcheckclient"
	"github.com/steveknoblock/Deep/internal/notebook"
)

// A share file holds the current document and the notebook's notes, and not
// archived notes, old versions or other notebooks' documents.
func TestShareFileHoldsOnlyTheNotebook(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		q := req.URL.Query()
		switch req.URL.Path {
		case "/whoami":
			io.WriteString(w, `{"user_id":"u1"}`)
		case "/names":
			if q.Get("namespace") == "u1/deep/notebook" {
				io.WriteString(w, `[{"label":"t","hash":"doc2"},{"label":"other","hash":"otherdoc"}]`)
				return
			}
			io.WriteString(w, `[]`)
		case "/relations":
			switch q.Get("rel") {
			case "deep:supersedes":
				io.WriteString(w, `{"relations":[{"from":"doc2","to":"doc1","owner":"u1"}]}`)
			case "deep:archived-in":
				io.WriteString(w, `{"relations":[{"from":"gone","to":"t:true","owner":"u1"}]}`)
			default:
				io.WriteString(w, `{"relations":[]}`)
			}
		case "/query":
			io.WriteString(w, `["doc1","old","gone","doc2","otherdoc","new"]`)
		case "/bulk/objects":
			var body struct{ Hashes []string }
			json.NewDecoder(req.Body).Decode(&body)
			for _, h := range body.Hashes {
				json.NewEncoder(w).Encode(map[string]any{"hash": h, "found": true, "content": "text of " + h, "created": "2025-01-02T03:04:05Z", "tags": []string{"t"}})
			}
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(srv.Close)
	svc := notebook.NewService(hatcheckclient.New(srv.URL))
	auth := hatcheckclient.AuthContext{SessionJWT: "session"}

	file, err := svc.ShareFile(t.Context(), auth, "t")
	if err != nil {
		t.Fatal(err)
	}
	var sent []string
	var list string
	for _, l := range strings.Split(strings.TrimSpace(string(file)), "\n") {
		var v struct{ Kind, Content string }
		if err := json.Unmarshal([]byte(l), &v); err != nil {
			t.Fatal(err)
		}
		if v.Kind != "object" {
			continue
		}
		if strings.HasPrefix(v.Content, "{") {
			list = v.Content
		} else {
			sent = append(sent, strings.TrimPrefix(v.Content, "text of "))
		}
	}
	if got := strings.Join(sent, ","); got != "doc2,new,old" {
		t.Errorf("objects sent: %s", got)
	}
	if list != `{"kind":"deep-share","tag":"t","document":"doc2","notes":["new","old"]}` {
		t.Errorf("contents list: %s", list)
	}

	if _, err := svc.ShareFile(t.Context(), auth, "nodoc"); !errors.Is(err, notebook.ErrNoDocument) {
		t.Errorf("no document: %v", err)
	}
	for _, from := range []string{"", "a/b", "..", "deep", "notebook"} {
		if _, err := svc.Import(t.Context(), auth, from, nil, false); !errors.Is(err, notebook.ErrSenderName) {
			t.Errorf("sender %q: %v", from, err)
		}
	}
}

// Shared with me lists only names that were imported under the sender they
// are filed under.
func TestSharedListsOnlyWhatWasImported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/whoami":
			io.WriteString(w, `{"user_id":"u1"}`)
		case "/names":
			io.WriteString(w, `[{"label":"ann/deep/share/t","hash":"m","origin":"ann"},
				{"label":"bob/deep/share/mine","hash":"m"},
				{"label":"cat/deep/share/x","hash":"m","origin":"dan"},
				{"label":"deep/notebook/t","hash":"d"}]`)
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(srv.Close)
	svc := notebook.NewService(hatcheckclient.New(srv.URL))
	refs, err := svc.Shared(t.Context(), hatcheckclient.AuthContext{SessionJWT: "session"})
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].From != "ann" || refs[0].Tag != "t" {
		t.Errorf("shared: %+v", refs)
	}
}
