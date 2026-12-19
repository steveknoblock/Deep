package main

import (
	"strings"
	"testing"

	"github.com/steveknoblock/Deep/internal/hatcheckclient"
	"github.com/steveknoblock/Deep/internal/notebook"
)

// --- whose documents a user sees ---

func TestOwnNamespaceWinsOverSharedAndLegacy(t *testing.T) {
	f := &nsFake{names: map[string][]hatcheckclient.NameEntry{
		notebook.NamespaceFor(testUser): {{Label: "cooking", Hash: "h-mine"}},
		notebook.Namespace:              {{Label: "cooking", Hash: "h-shared"}, {Label: "film", Hash: "h-f"}},
		notebook.LegacyNamespace:        {{Label: "cooking", Hash: "h-old"}, {Label: "audio", Hash: "h-a"}},
		// Another user's notebooks are never read for this user.
		notebook.NamespaceFor("u2"): {{Label: "secret-plans", Hash: "h-u2"}},
	}}
	svc := newNSService(t, f)

	tags, err := svc.ListNotebooks(t.Context(), nsAuth())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{notebook.UncategorizedTag, "audio", "cooking", "film"}
	if strings.Join(tags, ",") != strings.Join(want, ",") {
		t.Errorf("tags = %v, want %v", tags, want)
	}
}

func TestNamespaceForIsInsideTheUsersOwnArea(t *testing.T) {
	if got := notebook.NamespaceFor("user-test-123"); got != "user-test-123/deep/notebook" {
		t.Errorf("NamespaceFor = %q", got)
	}
}

func TestSavingMovesANotebookIntoTheUsersNamespace(t *testing.T) {
	f := &nsFake{names: map[string][]hatcheckclient.NameEntry{
		notebook.Namespace: {{Label: "cooking", Hash: "h-shared"}},
	}}
	svc := newNSService(t, f)
	if _, err := svc.SaveDocument(t.Context(), nsAuth(), "cooking", "# mine", nil); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.setName) != 1 || f.setName[0] != testUser+"/deep/notebook/cooking->newdoc" {
		t.Errorf("names written = %v, want only the user's own namespace", f.setName)
	}
}

func TestWhoAmIIsAskedOncePerSession(t *testing.T) {
	f := &nsFake{}
	svc := newNSService(t, f)
	for i := 0; i < 3; i++ {
		if _, err := svc.ListNotebooks(t.Context(), nsAuth()); err != nil {
			t.Fatal(err)
		}
	}
	other := hatcheckclient.AuthContext{SessionJWT: "someone-elses-jwt"}
	if _, err := svc.ListNotebooks(t.Context(), other); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.whoami != 2 {
		t.Errorf("/whoami called %d times, want 2 (once per session)", f.whoami)
	}
}

// --- whose relations count ---

// Anyone can record a relation about anyone's post. Only the notebook
// owner's own (or unowned, older) relations may decide what is archived.
func TestOtherUsersArchiveRelationsAreIgnored(t *testing.T) {
	f := &fakeHatcheck{n: 5}
	inCooking := func(owner string, archived bool, hash string) hatcheckclient.Relation {
		return hatcheckclient.Relation{From: hash, Rel: notebook.RelArchivedIn, To: notebook.ArchivedInValue("cooking", archived), Owner: owner}
	}
	f.mu.Lock()
	f.archivedInLog = []hatcheckclient.Relation{
		inCooking("u2", true, "p001"),      // a stranger tries to hide a post
		inCooking(testUser, true, "p002"),  // the owner's own
		inCooking("", true, "p003"),        // recorded before owners were kept
		inCooking("u2", true, "p004"),      // stranger again...
		inCooking(testUser, false, "p004"), // ...but the owner's later entry decides
	}
	f.archiveLog = []hatcheckclient.Relation{
		{From: "p005", Rel: notebook.RelArchived, To: notebook.ArchivedTrue, Owner: "u2"},
	}
	f.mu.Unlock()

	_, page := getPageFor(t, f, "cooking", "")
	shown := strings.Join(streamHashes(page), ",")
	if shown != "p005,p004,p001" {
		t.Errorf("shown = %s, want p005,p004,p001 (p002 and p003 are the owner's own archives; strangers' entries are ignored)", shown)
	}
	if page.ArchivedCount != 2 {
		t.Errorf("archived_count = %d, want 2", page.ArchivedCount)
	}
}

func TestOtherUsersVersionRelationsAreIgnored(t *testing.T) {
	// A stranger records that their text supersedes the document, and
	// that p002 was merged into it. Neither may change the stream.
	f := &fakeHatcheck{n: 3, docHash: "doc", oldVersion: "old", versionOwner: "u2"}
	_, page := getPage(t, f, "")
	hashes := strings.Join(streamHashes(page), ",")
	if !strings.Contains(hashes, "old") {
		t.Errorf("stream = %s: a stranger's supersedes relation hid a post", hashes)
	}
	for _, p := range page.Stream {
		if p.Merged {
			t.Errorf("%s shows as merged on a stranger's say-so", p.Hash)
		}
	}

	// The same relations made by the owner do count.
	f = &fakeHatcheck{n: 3, docHash: "doc", oldVersion: "old", versionOwner: testUser}
	_, page = getPage(t, f, "")
	if strings.Contains(strings.Join(streamHashes(page), ","), "old") {
		t.Error("the owner's own supersedes relation was ignored")
	}
	merged := false
	for _, p := range page.Stream {
		merged = merged || p.Merged
	}
	if !merged {
		t.Error("the owner's own merged-from relation was ignored")
	}
}
