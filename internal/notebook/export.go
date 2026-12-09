package notebook

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/steveknoblock/Deep/internal/hatcheckclient"
)

// The backup export is assembled by the browser from three small requests,
// not streamed from one long one: a whole-Deep export is tens of thousands of
// objects, and the session token lasts only a few minutes, so a single
// request would be cut off partway. ExportPlan says what exists, TagHashes
// lists the objects under one tag, and ExportObjects returns the content of
// one batch of objects. Nothing here writes to Hatcheck or leaves a name
// behind.

// MaxExportBatch bounds how many objects one ExportObjects call returns.
const MaxExportBatch = 200

// ErrExportBatchTooLarge is returned when ExportObjects is asked for more
// than MaxExportBatch hashes.
var ErrExportBatchTooLarge = errors.New("notebook: too many hashes in one export batch")

// exportPredicates lists every relation predicate Deep reads or has ever
// written, legacy names first. Within one predicate the relations keep their
// log order; archived state is a toggle where the last entry wins, so a
// restore must replay them in that order.
var exportPredicates = []string{
	legacyRelSupersedes, RelSupersedes,
	legacyRelMergedFrom, RelMergedFrom,
	legacyRelArchived, RelArchived, RelArchivedIn,
}

// ExportName is one notebook document pointer: namespace/label -> hash.
type ExportName struct {
	Namespace string `json:"namespace"`
	Label     string `json:"label"`
	Hash      string `json:"hash"`
}

// ExportRelation is one relation from Hatcheck's log.
type ExportRelation struct {
	Rel  string `json:"rel"`
	From string `json:"from"`
	To   string `json:"to"`
}

// ExportPlan is what a whole-Deep backup has to cover: every tag in the
// store, every notebook document pointer (current and legacy namespace), and
// every Deep relation in log order.
type ExportPlan struct {
	Tags      []string         `json:"tags"`
	Names     []ExportName     `json:"names"`
	Relations []ExportRelation `json:"relations"`
}

// ExportObject is one stored object with the metadata a restore needs.
type ExportObject struct {
	Hash    string   `json:"hash"`
	Content string   `json:"content"`
	Created string   `json:"created,omitempty"`
	Tags    []string `json:"tags,omitempty"`
	// Failed is true if the object could not be read; the export keeps a
	// marker for it instead of failing the whole backup.
	Failed bool `json:"failed,omitempty"`
}

// ExportPlan gathers the tags, document names and relations to back up.
func (s *Service) ExportPlan(ctx context.Context, auth hatcheckclient.AuthContext) (*ExportPlan, error) {
	tags, err := s.Hatcheck.Tags(ctx, auth)
	if err != nil {
		return nil, fmt.Errorf("listing tags: %w", err)
	}
	sort.Strings(tags)

	plan := &ExportPlan{Tags: tags, Names: []ExportName{}, Relations: []ExportRelation{}}
	if plan.Tags == nil {
		plan.Tags = []string{}
	}

	for _, ns := range []string{Namespace, LegacyNamespace} {
		names, err := s.Hatcheck.Names(ctx, auth, ns)
		if err != nil {
			return nil, fmt.Errorf("listing %s names: %w", ns, err)
		}
		for _, n := range names {
			plan.Names = append(plan.Names, ExportName{Namespace: ns, Label: n.Label, Hash: n.Hash})
		}
	}

	for _, pred := range exportPredicates {
		rels, err := s.Hatcheck.RelationsByPredicate(ctx, auth, pred)
		if err != nil {
			return nil, fmt.Errorf("reading %s relations: %w", pred, err)
		}
		for _, r := range rels {
			plan.Relations = append(plan.Relations, ExportRelation{Rel: r.Rel, From: r.From, To: r.To})
		}
	}
	return plan, nil
}

// TagHashes returns every object hash carrying tag, in the order Hatcheck
// stored them.
func (s *Service) TagHashes(ctx context.Context, auth hatcheckclient.AuthContext, tag string) ([]string, error) {
	hashes, err := s.Hatcheck.QueryTag(ctx, auth, tag)
	if err != nil {
		return nil, fmt.Errorf("listing objects tagged %q: %w", tag, err)
	}
	if hashes == nil {
		hashes = []string{}
	}
	return hashes, nil
}

// ExportObjects reads a batch of objects (content, creation time and tags),
// a few at a time, returning them in the order requested. An object that
// cannot be read comes back marked Failed rather than failing the batch.
func (s *Service) ExportObjects(ctx context.Context, auth hatcheckclient.AuthContext, hashes []string) ([]ExportObject, error) {
	if len(hashes) > MaxExportBatch {
		return nil, ErrExportBatchTooLarge
	}
	out := make([]ExportObject, len(hashes))
	sem := make(chan struct{}, fetchConcurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var authErr error
	for i, h := range hashes {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, h string) {
			defer wg.Done()
			defer func() { <-sem }()
			obj, err := s.exportObject(ctx, auth, h)
			if err != nil {
				mu.Lock()
				if authErr == nil {
					authErr = err
				}
				mu.Unlock()
			}
			out[i] = obj
		}(i, h)
	}
	wg.Wait()

	// A rejected session fails every read the same way. Report that to the
	// caller (so the browser can react) instead of returning a batch of
	// "failed" objects that a backup would silently keep.
	if authErr != nil {
		return nil, authErr
	}
	return out, nil
}

// exportObject reads one object. A read failure comes back as a Failed
// marker, except that a rejected session or capability (401/403) is returned
// as an error, since it means nothing further can be read.
func (s *Service) exportObject(ctx context.Context, auth hatcheckclient.AuthContext, hash string) (ExportObject, error) {
	content, contentErr := s.Hatcheck.Fetch(ctx, auth, hash)
	meta, metaErr := s.Hatcheck.ObjectMetaFor(ctx, auth, hash)
	for _, err := range []error{contentErr, metaErr} {
		var se *hatcheckclient.StatusError
		if errors.As(err, &se) && (se.Code == 401 || se.Code == 403) {
			return ExportObject{}, err
		}
	}
	if contentErr != nil || metaErr != nil {
		return ExportObject{Hash: hash, Failed: true}, nil
	}
	return ExportObject{Hash: hash, Content: content, Created: meta.Created, Tags: meta.Tags}, nil
}
