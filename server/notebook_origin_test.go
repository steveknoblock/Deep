package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/steveknoblock/Deep/internal/hatcheckclient"
	"github.com/steveknoblock/Deep/internal/notebook"
)

// Nothing that arrived through an import shows up as the user's own, or
// changes what their notebook shows, even though they are recorded as its
// owner.
func TestImportedDataStaysOutOfYourNotebooks(t *testing.T) {
	var tagQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		q := req.URL.Query()
		switch req.URL.Path {
		case "/whoami":
			io.WriteString(w, `{"user_id":"u1"}`)
		case "/names":
			if q.Get("namespace") == "u1/deep/notebook" {
				io.WriteString(w, `[{"label":"mine","hash":"d"},{"label":"theirs","hash":"e","origin":"deep"}]`)
				return
			}
			io.WriteString(w, `[]`)
		case "/tags":
			if q.Get("own") != "1" {
				t.Errorf("tags requested without own=1: %q", req.URL.RawQuery)
			}
			io.WriteString(w, `["mine","posted"]`)
		case "/query":
			tagQuery = req.URL.RawQuery
			io.WriteString(w, `["p1"]`)
		case "/relations":
			if q.Get("rel") == "deep:archived-in" {
				io.WriteString(w, `{"relations":[{"from":"p1","rel":"deep:archived-in","to":"mine:true","owner":"u1","origin":"alice"}]}`)
				return
			}
			io.WriteString(w, `{"relations":[],"outgoing":[],"incoming":[]}`)
		case "/fetch":
			io.WriteString(w, "text")
		case "/object-meta":
			io.WriteString(w, `{}`)
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(srv.Close)
	svc := notebook.NewService(hatcheckclient.New(srv.URL))
	auth := hatcheckclient.AuthContext{SessionJWT: "session"}

	tags, err := svc.ListNotebooks(t.Context(), auth)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(tags, ","); got != "uncategorized,mine,posted" {
		t.Errorf("notebooks: %s", got)
	}

	view, err := svc.GetNotebook(t.Context(), auth, "mine", notebook.PageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tagQuery, "own=1") {
		t.Errorf("tag query does not ask for own posts: %s", tagQuery)
	}
	if view.ArchivedCount != 0 || len(view.Stream) != 1 {
		t.Errorf("an imported relation archived the post: %+v", view)
	}
}
