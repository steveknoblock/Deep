package notebook

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/steveknoblock/Deep/internal/hatcheckclient"
)

// A share file is one notebook for someone else to read: its current document
// and its notes, in the backup file format, so Hatcheck's /import/backup can
// take it. It also holds a contents list (a manifest) under the name
// <sender>/deep/share/<tag>. The recipient finds it at
// <recipient>/<sender name>/deep/share/<tag>, and that list alone decides
// what Shared with me shows.

const (
	sharePath = "deep/share/"
	shareKind = "deep-share"
	// SharedPageSize is how many shared notes one request returns.
	SharedPageSize = 50
)

type manifest struct {
	Kind     string   `json:"kind"`
	Tag      string   `json:"tag"`
	Document string   `json:"document"`
	Notes    []string `json:"notes"` // newest first
}

var (
	// ErrNoDocument is returned when a notebook has no document to share.
	ErrNoDocument = errors.New("save the notebook's document before sharing it")
	// ErrNotShared is returned when no such notebook has been shared with you.
	ErrNotShared = errors.New("nothing has been shared under that name")
	// ErrSenderName is returned for a sender name that cannot be used.
	ErrSenderName = errors.New("name the sender using letters, digits, '.', '_' or '-' (up to 64), other than \"deep\" and \"notebook\"")
)

var senderPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// ShareFile builds the share file for tag. It holds the current document and
// the notes in the notebook's stream, leaving out archived notes, older
// document versions, other notebooks' documents and anything imported.
func (s *Service) ShareFile(ctx context.Context, auth hatcheckclient.AuthContext, tag string) ([]byte, error) {
	userID, err := s.userID(ctx, auth)
	if err != nil {
		return nil, fmt.Errorf("identifying user: %w", err)
	}
	names, err := s.documentNames(ctx, auth, userID)
	if err != nil {
		return nil, fmt.Errorf("reading notebook names: %w", err)
	}
	m := manifest{Kind: shareKind, Tag: tag, Notes: []string{}}
	documents := map[string]bool{}
	for _, n := range names {
		documents[n.Hash] = true
		if n.Label == tag {
			m.Document = n.Hash
		}
	}
	if m.Document == "" {
		return nil, ErrNoDocument
	}
	for _, rel := range []string{RelSupersedes, legacyRelSupersedes} {
		versions, err := s.Hatcheck.RelationsByPredicate(ctx, auth, rel)
		if err != nil {
			return nil, fmt.Errorf("reading document versions: %w", err)
		}
		for _, r := range versions {
			if trusted(r, userID) {
				documents[r.From], documents[r.To] = true, true
			}
		}
	}
	archived, err := s.archivedPosts(ctx, auth, userID, tag)
	if err != nil {
		return nil, fmt.Errorf("reading archived posts: %w", err)
	}
	hashes, err := s.Hatcheck.QueryTag(ctx, auth, tag)
	if err != nil {
		return nil, fmt.Errorf("querying tag stream: %w", err)
	}
	for i := len(hashes) - 1; i >= 0; i-- {
		if !documents[hashes[i]] && !archived[hashes[i]] {
			m.Notes = append(m.Notes, hashes[i])
		}
	}

	objects, err := s.allObjects(ctx, auth, append([]string{m.Document}, m.Notes...))
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	line := func(v any) {
		if err == nil {
			err = enc.Encode(v)
		}
	}
	object := func(hash, content string) {
		line(map[string]any{"kind": "object", "hash": hash, "content": content})
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	entry := func(op, created string, payload any) {
		line(map[string]any{"kind": "entry", "entry": map[string]any{"op": op, "created": created, "owner": userID, "payload": payload}})
	}

	line(map[string]any{"kind": "header", "format": "hatcheck-backup", "version": 1, "user": userID})
	for _, o := range objects {
		created := o.Created
		if created == "" || strings.HasPrefix(created, "0001-") {
			created = now
		}
		object(o.Hash, o.Content)
		entry(opStash, created, struct {
			Hash string   `json:"hash"`
			Size int      `json:"size"`
			Tags []string `json:"tags"`
		}{o.Hash, len(o.Content), o.Tags})
	}
	list, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(list)
	listHash := hex.EncodeToString(sum[:])
	object(listHash, string(list))
	entry(opNameCreate, now, map[string]string{"label": userID + "/" + sharePath + tag, "hash": listHash})
	if err != nil {
		return nil, fmt.Errorf("writing share file: %w", err)
	}
	return buf.Bytes(), nil
}

// allObjects reads every hash, in order, asking again for those Hatcheck puts
// off. A share with a missing note would be wrong, so any failure stops it.
func (s *Service) allObjects(ctx context.Context, auth hatcheckclient.AuthContext, hashes []string) ([]hatcheckclient.BulkObject, error) {
	got := map[string]hatcheckclient.BulkObject{}
	waiting := hashes
	for len(waiting) > 0 {
		n := min(len(waiting), hatcheckclient.MaxBulkObjects)
		objects, err := s.Hatcheck.BulkObjects(ctx, auth, waiting[:n])
		if err != nil {
			return nil, fmt.Errorf("reading notes: %w", err)
		}
		var deferred []string
		for _, o := range objects {
			switch {
			case o.Deferred:
				deferred = append(deferred, o.Hash)
			case !o.Found:
				return nil, fmt.Errorf("a note could not be read (%s)", o.Hash)
			default:
				got[o.Hash] = o
			}
		}
		if len(deferred) == n {
			return nil, errors.New("reading notes: Hatcheck returned no content")
		}
		waiting = append(deferred, waiting[n:]...)
	}
	out := make([]hatcheckclient.BulkObject, 0, len(hashes))
	seen := map[string]bool{}
	for _, h := range hashes {
		o, ok := got[h]
		if !ok {
			return nil, fmt.Errorf("a note could not be read (%s)", h)
		}
		if !seen[h] {
			seen[h] = true
			out = append(out, o)
		}
	}
	return out, nil
}

// Import passes one batch of someone else's share file to Hatcheck, which
// files it under the name from, apart from the user's own data. Nothing is
// written unless apply is true.
func (s *Service) Import(ctx context.Context, auth hatcheckclient.AuthContext, from string, batch []byte, apply bool) (json.RawMessage, error) {
	// "deep" and "notebook" would file the sender's names where the user's
	// own notebooks live.
	if !senderPattern.MatchString(from) || strings.Trim(from, ".") == "" || from == "deep" || from == "notebook" {
		return nil, ErrSenderName
	}
	query := url.Values{"from": {from}}
	if !apply {
		query.Set("dry_run", "1")
	}
	report, err := s.Hatcheck.ImportBackup(ctx, auth, query, batch)
	if err != nil {
		return nil, fmt.Errorf("importing: %w", err)
	}
	return report, nil
}

// SharedRef names one notebook shared with the user.
type SharedRef struct {
	From string `json:"from"`
	Tag  string `json:"tag"`

	hash string
}

// SharedNotebook is one page of a shared notebook.
type SharedNotebook struct {
	From     string `json:"from"`
	Tag      string `json:"tag"`
	Document string `json:"document"`
	Notes    []Post `json:"notes"`
	Total    int    `json:"total"`
	// Next is the offset of the next page, 0 if this is the last.
	Next int `json:"next"`
}

// Shared lists the notebooks shared with the user, grouped by sender.
func (s *Service) Shared(ctx context.Context, auth hatcheckclient.AuthContext) ([]SharedRef, error) {
	userID, err := s.userID(ctx, auth)
	if err != nil {
		return nil, fmt.Errorf("identifying user: %w", err)
	}
	names, err := s.Hatcheck.Names(ctx, auth, userID)
	if err != nil {
		return nil, fmt.Errorf("reading names: %w", err)
	}
	refs := []SharedRef{}
	for _, n := range names {
		from, tag, ok := strings.Cut(n.Label, "/"+sharePath)
		// Only what was imported under that very name counts as shared.
		if ok && tag != "" && n.Origin == from && !strings.Contains(from, "/") {
			refs = append(refs, SharedRef{From: from, Tag: tag, hash: n.Hash})
		}
	}
	return refs, nil
}

// SharedNotebook returns a shared notebook's document and one page of its
// notes, starting at offset.
func (s *Service) SharedNotebook(ctx context.Context, auth hatcheckclient.AuthContext, from, tag string, offset int) (*SharedNotebook, error) {
	refs, err := s.Shared(ctx, auth)
	if err != nil {
		return nil, err
	}
	for _, ref := range refs {
		if ref.From != from || ref.Tag != tag {
			continue
		}
		list, err := s.Hatcheck.Fetch(ctx, auth, ref.hash)
		if err != nil {
			return nil, fmt.Errorf("reading the contents list: %w", err)
		}
		var m manifest
		if err := json.Unmarshal([]byte(list), &m); err != nil || m.Kind != shareKind {
			return nil, ErrNotShared
		}
		document, err := s.Hatcheck.Fetch(ctx, auth, m.Document)
		if err != nil {
			return nil, fmt.Errorf("reading the document: %w", err)
		}
		view := &SharedNotebook{From: from, Tag: tag, Document: document, Total: len(m.Notes)}
		start := max(0, min(offset, len(m.Notes)))
		end := min(start+SharedPageSize, len(m.Notes))
		view.Notes = s.fetchPosts(ctx, auth, m.Notes[start:end])
		if end < len(m.Notes) {
			view.Next = end
		}
		return view, nil
	}
	return nil, ErrNotShared
}
