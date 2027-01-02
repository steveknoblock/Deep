package main

import (
	"strings"
	"testing"

	"github.com/steveknoblock/Deep/internal/hatcheckclient"
)

func namesIn(namespace string, labels ...string) map[string][]hatcheckclient.NameEntry {
	var names []hatcheckclient.NameEntry
	for _, l := range labels {
		names = append(names, hatcheckclient.NameEntry{Label: l, Hash: "h"})
	}
	return map[string][]hatcheckclient.NameEntry{namespace: names}
}

// A tag with posts but no saved document is listed, and a document's name
// wins over the lowercased tag for the same notebook.
func TestListNotebooksIncludesTagsWithoutDocuments(t *testing.T) {
	f := &nsFake{tags: []string{"cooking", "gardening", "uncategorized"}}
	f.names = namesIn("u1/deep/notebook", "Cooking", "zoo")
	tags, err := newNSService(t, f).ListNotebooks(t.Context(), nsAuth())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(tags, ","), "uncategorized,Cooking,gardening,zoo"; got != want {
		t.Errorf("notebooks = %s, want %s", got, want)
	}
}
