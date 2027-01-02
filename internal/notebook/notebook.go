// Package notebook implements the Notebook application on top of Hatcheck's
// generic primitives (stashes, tags, names, relations). Hatcheck itself has
// no notion of a "document" or a "post" — those concepts, and the rules for
// how they compose (a document is a post referenced by deep/notebook/<tag>; a
// version is superseded by writing a supersedes relation), live entirely
// here, not in Hatcheck.
package notebook

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/steveknoblock/Deep/internal/hatcheckclient"
)

// Namespace is the shared, unowned namespace notebook documents lived in
// before each user had their own: deep/notebook/<tag>. It is still read, so a
// notebook that has not been saved since keeps working, but never written —
// Hatcheck lets only an admin change names there. Saving a notebook writes
// its name under the user's own namespace (see NamespaceFor), which moves
// that notebook over the next time it is saved.
const Namespace = "deep/notebook"

// NamespaceFor is the namespace holding one user's notebook documents:
// <user ID>/deep/notebook, so each tag's current document is
// <user ID>/deep/notebook/<tag>. Hatcheck lets a user change only names that
// start with their own user ID, so no one else can repoint it, and a
// whole-namespace export of it selects exactly that user's documents.
func NamespaceFor(userID string) string { return userID + "/" + Namespace }

// LegacyNamespace is where documents lived before Namespace was adopted
// (notebook/<tag>). It is read like Namespace, and never written.
//
// A name under the user's own namespace takes precedence over one under
// Namespace, which takes precedence over one under LegacyNamespace. Until a
// notebook is saved, a user therefore starts from the old shared document of
// the same tag, if there is one.
const LegacyNamespace = "notebook"

// trusted reports whether a relation counts for userID's notebooks: one made
// here by them, or one with no owner, which predates owners being kept.
// Reading is open to every user, so anyone can record a relation about
// anyone's post; only the notebook owner's own relations may decide what is
// archived, merged or superseded in their notebook. An imported relation is
// recorded as the importer's, so it is refused by its origin.
func trusted(r hatcheckclient.Relation, userID string) bool {
	return r.Origin == "" && (r.Owner == "" || r.Owner == userID)
}

// ownNames lists the names in a namespace, leaving out imported ones.
func (s *Service) ownNames(ctx context.Context, auth hatcheckclient.AuthContext, namespace string) ([]hatcheckclient.NameEntry, error) {
	names, err := s.Hatcheck.Names(ctx, auth, namespace)
	if err != nil {
		return nil, err
	}
	own := names[:0]
	for _, n := range names {
		if n.Origin == "" {
			own = append(own, n)
		}
	}
	return own, nil
}

// Document is the current, editable text for a tag.
type Document struct {
	Hash    string `json:"hash"`
	Content string `json:"content"`
}

// Post is a single entry in a tag's stream.
type Post struct {
	Hash    string `json:"hash"`
	Content string `json:"content"`
	Created string `json:"created,omitempty"`
	Failed  bool   `json:"failed,omitempty"`
	// Merged is true if this post has been merged into some version of the
	// document (possibly an earlier one than the current version). It
	// reflects that a merge happened, not that the post's text is still
	// present in the document now — later edits could have removed it.
	Merged bool `json:"merged,omitempty"`
	// Archived is true if the post is currently archived. Archived posts are
	// only returned when the caller asked for them (PageOptions.IncludeArchived).
	Archived bool `json:"archived,omitempty"`
}

// RelArchivedIn is the relation predicate that records a post's archived
// state in one notebook. Archiving is per notebook: a post tagged
// #cooking #apple-notes can be archived in #cooking and still show in
// #apple-notes. The relation's "to" field holds the notebook's tag and the
// state, joined by a colon ("cooking:true", "cooking:false"; see
// ArchivedInValue). It is one predicate for every notebook, rather than one
// per tag, because relations carry no timestamp: entries under different
// predicates can't be ordered against each other, whereas entries under one
// predicate keep their log order — and for a given post and tag the last one
// wins. Archiving never changes the post itself (its hash and text stay as
// they were), so it is reversible.
const RelArchivedIn = "deep:archived-in"

// RelArchived is the predicate Deep used while archiving was global: one
// entry hid the post in every notebook. It is still read so posts archived
// that way stay archived, but no longer written. A deep:archived-in entry
// for a notebook takes precedence over it in that notebook (see
// archivedPosts).
const (
	RelArchived   = "deep:archived"
	ArchivedTrue  = "true"
	ArchivedFalse = "false"
)

// ArchivedInValue builds the "to" field of a RelArchivedIn relation.
func ArchivedInValue(tag string, archived bool) string {
	if archived {
		return tag + ":" + ArchivedTrue
	}
	return tag + ":" + ArchivedFalse
}

// parseArchivedIn splits a RelArchivedIn "to" field into its tag and state.
// It splits on the last colon, so a tag that itself contains a colon still
// parses. ok is false for a value that isn't "<tag>:true" or "<tag>:false".
func parseArchivedIn(value string) (tag string, archived bool, ok bool) {
	i := strings.LastIndex(value, ":")
	if i <= 0 {
		return "", false, false
	}
	switch value[i+1:] {
	case ArchivedTrue:
		return value[:i], true, true
	case ArchivedFalse:
		return value[:i], false, true
	}
	return "", false, false
}

// Deep's other relation predicates. Hatcheck's relation index is one global
// keyspace shared by every client of the store, so Deep's vocabulary carries
// a "deep:" prefix to keep another app's "archived" (or similar) from being
// read as Deep's.
const (
	RelSupersedes = "deep:supersedes"
	RelMergedFrom = "deep:merged-from"
)

// Unprefixed predicates Deep wrote before the "deep:" prefix was adopted.
// They are still read so existing data keeps working, but never written. For
// archived state, legacy entries are replayed before prefixed ones: relations
// carry no timestamp, so entries under different predicates can't be ordered
// against each other, but every legacy entry was written before any prefixed
// one, so replaying them in that order lets the newer entry win.
const (
	legacyRelArchived   = "archived"
	legacyRelSupersedes = "supersedes"
	legacyRelMergedFrom = "merged-from"
)

// View is the composed response for a tag: its current document (nil if
// none exists yet) and its live stream, with every past document version
// already excluded.
type View struct {
	Tag      string    `json:"tag"`
	Document *Document `json:"document"`
	// Stream is one page of the tag's posts, newest first.
	Stream []Post `json:"stream"`
	// Total is how many posts the tag has in all that this view covers, not
	// just on this page: past document versions are never counted, and
	// archived posts are counted only when PageOptions.IncludeArchived is set.
	Total int `json:"total"`
	// ArchivedCount is how many of the tag's posts are archived, whether or
	// not this view includes them, so the UI can offer "Show N archived".
	ArchivedCount int `json:"archived_count"`
	// HasMore reports whether older posts exist beyond this page; if so,
	// NextBefore is the cursor to pass as PageOptions.Before to get them.
	HasMore    bool   `json:"has_more"`
	NextBefore string `json:"next_before,omitempty"`
}

// DefaultPageSize and MaxPageSize bound how many posts one GetNotebook call
// fetches. Each post costs Hatcheck round-trips, so an unbounded stream makes
// a large notebook unusably slow to open.
const (
	DefaultPageSize = 50
	MaxPageSize     = 200
)

// fetchConcurrency is how many posts are fetched from Hatcheck in parallel.
const fetchConcurrency = 8

// ErrBadCursor is returned when PageOptions.Before names a post that is not
// in the tag's live stream (for example, a mistyped or stale cursor).
var ErrBadCursor = errors.New("notebook: unknown page cursor")

// PageOptions selects which page of a tag's stream GetNotebook returns.
type PageOptions struct {
	// Limit is the page size; 0 means DefaultPageSize, and anything above
	// MaxPageSize is capped.
	Limit int
	// Before is the cursor from the previous page's NextBefore: the page
	// returned holds the posts older than that post. Empty means the newest.
	Before string
	// IncludeArchived keeps archived posts in the stream (each flagged
	// Archived). By default they are hidden.
	IncludeArchived bool
}

// Service implements the Notebook application against a Hatcheck server.
type Service struct {
	Hatcheck *hatcheckclient.Client

	// versionInfoCache memoizes, per hash, its supersedes-predecessor and
	// the posts merged into it. Both are immutable facts once the relevant
	// relations are written — they never need invalidating — so a single
	// process-wide cache, shared across every request, is strictly correct,
	// not just an optimization. It is keyed by user as well as hash because
	// which relations count depends on whose notebook is being read. (The equivalent cache in
	// notebook.html's earlier, client-side version was necessarily
	// per-browser-tab; here it's shared for real.)
	versionInfoCache sync.Map // userID + NUL + hash (string) -> versionInfo

	// identities remembers which user each session belongs to.
	identities identityCache
}

// versionInfo holds what a single hash's relations say about it: what it
// superseded (if anything) and what was merged into it (if anything).
type versionInfo struct {
	predecessor string   // "" if this is the first version
	mergedFrom  []string // post hashes merged into this version, if any
}

// NewService creates a Notebook Service backed by the given Hatcheck client.
func NewService(hc *hatcheckclient.Client) *Service {
	return &Service{Hatcheck: hc}
}

// documentNames returns every tag's current document name for userID,
// reading the user's own namespace, then Namespace, then LegacyNamespace, and
// letting an entry in an earlier one win over one for the same tag in a later
// one. The result is sorted case-insensitively by label, the order Hatcheck
// gives a single namespace, so merging them doesn't change how notebooks are
// listed.
func (s *Service) documentNames(ctx context.Context, auth hatcheckclient.AuthContext, userID string) ([]hatcheckclient.NameEntry, error) {
	seen := make(map[string]bool)
	var merged []hatcheckclient.NameEntry
	for _, ns := range []string{NamespaceFor(userID), Namespace, LegacyNamespace} {
		names, err := s.ownNames(ctx, auth, ns)
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			if !seen[n.Label] {
				seen[n.Label] = true
				merged = append(merged, n)
			}
		}
	}
	sort.SliceStable(merged, func(i, j int) bool {
		return strings.ToLower(merged[i].Label) < strings.ToLower(merged[j].Label)
	})
	return merged, nil
}

// ListNotebooks returns every tag that has a document or a post, preceded by
// the always-present uncategorized tag.
func (s *Service) ListNotebooks(ctx context.Context, auth hatcheckclient.AuthContext) ([]string, error) {
	userID, err := s.userID(ctx, auth)
	if err != nil {
		return nil, fmt.Errorf("listing notebooks: %w", err)
	}
	names, err := s.documentNames(ctx, auth, userID)
	if err != nil {
		return nil, fmt.Errorf("listing notebooks: %w", err)
	}
	posted, err := s.Hatcheck.Tags(ctx, auth)
	if err != nil {
		return nil, fmt.Errorf("listing tags: %w", err)
	}

	// Hatcheck lowercases tags, so a document's name, which may not be, wins.
	seen := map[string]bool{UncategorizedTag: true}
	var rest []string
	add := func(tag string) {
		if key := strings.ToLower(tag); !seen[key] {
			seen[key] = true
			rest = append(rest, tag)
		}
	}
	for _, n := range names {
		add(n.Label)
	}
	for _, tag := range posted {
		add(tag)
	}
	sort.Slice(rest, func(i, j int) bool {
		return strings.ToLower(rest[i]) < strings.ToLower(rest[j])
	})

	// #uncategorized is always listed first, even before it has anything in
	// it, so untagged quick notes always have a visible place to be found.
	return append([]string{UncategorizedTag}, rest...), nil
}

// resolveVersionInfo returns hash's supersedes-predecessor and the posts
// merged into it, fetching /relations once and caching the result forever
// per Service's doc comment.
func (s *Service) resolveVersionInfo(ctx context.Context, auth hatcheckclient.AuthContext, userID, hash string) (versionInfo, error) {
	cacheKey := userID + "\x00" + hash
	if cached, ok := s.versionInfoCache.Load(cacheKey); ok {
		return cached.(versionInfo), nil
	}

	outgoing, _, err := s.Hatcheck.Relations(ctx, auth, hash)
	if err != nil {
		// Deliberately not cached — a transient error here shouldn't be
		// remembered as "nothing found" forever.
		return versionInfo{}, err
	}

	var info versionInfo
	for _, r := range outgoing {
		if !trusted(r, userID) {
			continue // someone else's claim about this document
		}
		switch r.Rel {
		case RelSupersedes, legacyRelSupersedes:
			if info.predecessor == "" {
				info.predecessor = r.To
			}
		case RelMergedFrom, legacyRelMergedFrom:
			info.mergedFrom = append(info.mergedFrom, r.To)
		}
	}
	s.versionInfoCache.Store(cacheKey, info)
	return info, nil
}

// documentVersionChain walks the supersedes chain backward from startHash,
// returning the set of every hash in it (startHash included) and the set
// of every post hash merged into any version in that chain. The name
// index only ever holds the current hash, but nothing in an event-sourced
// log actually discards history — this just reads back what SaveDocument's
// relations record, so the stream can exclude every past version (not only
// the current one) and flag every post that was ever merged in, even if
// via an earlier version than the one currently live.
func (s *Service) documentVersionChain(ctx context.Context, auth hatcheckclient.AuthContext, userID, startHash string) (versions map[string]bool, merged map[string]bool, err error) {
	versions = make(map[string]bool)
	merged = make(map[string]bool)
	current := startHash
	for current != "" && !versions[current] {
		versions[current] = true
		info, err := s.resolveVersionInfo(ctx, auth, userID, current)
		if err != nil {
			// Stop walking rather than fail the whole view — a partial
			// chain still excludes/flags what it found, which is strictly
			// better than finding nothing.
			break
		}
		for _, m := range info.mergedFrom {
			merged[m] = true
		}
		current = info.predecessor
	}
	return versions, merged, nil
}

// currentDocumentHash resolves deep/notebook/<tag> (or, failing that, the
// legacy notebook/<tag>) to its current hash, or "" if the tag has no
// document yet.
func (s *Service) currentDocumentHash(ctx context.Context, auth hatcheckclient.AuthContext, userID, tag string) (string, error) {
	names, err := s.documentNames(ctx, auth, userID)
	if err != nil {
		return "", err
	}
	for _, n := range names {
		if n.Label == tag {
			return n.Hash, nil
		}
	}
	return "", nil
}

// GetNotebook assembles the view for a tag: its current document (if any)
// plus one page of its stream, with every past document version excluded.
// This single call replaces what used to be five-plus independent, unordered
// round-trips from the browser.
//
// The stream is paged because opening a post costs Hatcheck round-trips:
// fetching every post in a tag with thousands of them made the notebook
// effectively impossible to open. Hatcheck's tag query returns hashes in the
// order they were stored, so Deep pages from the newest end without fetching
// the posts it skips, and the cursor is the hash of the last post returned.
func (s *Service) GetNotebook(ctx context.Context, auth hatcheckclient.AuthContext, tag string, page PageOptions) (*View, error) {
	userID, err := s.userID(ctx, auth)
	if err != nil {
		return nil, fmt.Errorf("identifying user: %w", err)
	}
	docHash, err := s.currentDocumentHash(ctx, auth, userID, tag)
	if err != nil {
		return nil, fmt.Errorf("resolving document: %w", err)
	}

	var doc *Document
	if docHash != "" {
		content, err := s.Hatcheck.Fetch(ctx, auth, docHash)
		if err != nil {
			return nil, fmt.Errorf("fetching document: %w", err)
		}
		doc = &Document{Hash: docHash, Content: content}
	}

	hashes, err := s.Hatcheck.QueryTag(ctx, auth, tag)
	if err != nil {
		return nil, fmt.Errorf("querying tag stream: %w", err)
	}

	var superseded map[string]bool
	var merged map[string]bool
	if docHash != "" {
		superseded, merged, err = s.documentVersionChain(ctx, auth, userID, docHash)
		if err != nil {
			return nil, fmt.Errorf("walking document version chain: %w", err)
		}
	}

	archived, err := s.archivedPosts(ctx, auth, userID, tag)
	if err != nil {
		return nil, fmt.Errorf("reading archived posts: %w", err)
	}

	// Newest first, with every past document version left out.
	live := make([]string, 0, len(hashes))
	for i := len(hashes) - 1; i >= 0; i-- {
		if !superseded[hashes[i]] {
			live = append(live, hashes[i])
		}
	}

	// The cursor is resolved against the live list *before* archived posts
	// are removed, so a cursor that names a post archived since the previous
	// page was fetched still works instead of turning into ErrBadCursor.
	cursor := -1
	if page.Before != "" {
		for i, h := range live {
			if h == page.Before {
				cursor = i
				break
			}
		}
		if cursor < 0 {
			return nil, ErrBadCursor
		}
	}

	// Archived posts are dropped here, before the list is sliced into pages,
	// so every page is full and Total counts what the caller can actually
	// page through. (Filtering after slicing would leave gaps in pages.)
	total, archivedCount := 0, 0
	var remaining []string // visible posts older than the cursor
	for i, h := range live {
		isArchived := archived[h]
		if isArchived {
			archivedCount++
			if !page.IncludeArchived {
				continue
			}
		}
		total++
		if i > cursor {
			remaining = append(remaining, h)
		}
	}

	limit := page.Limit
	if limit <= 0 {
		limit = DefaultPageSize
	}
	if limit > MaxPageSize {
		limit = MaxPageSize
	}
	end := limit
	if end > len(remaining) {
		end = len(remaining)
	}

	posts := s.fetchPosts(ctx, auth, remaining[:end])
	for i := range posts {
		posts[i].Merged = merged[posts[i].Hash]
		posts[i].Archived = archived[posts[i].Hash]
	}

	view := &View{Tag: tag, Document: doc, Stream: posts, Total: total, ArchivedCount: archivedCount}
	if end < len(remaining) && len(posts) > 0 {
		view.HasMore = true
		view.NextBefore = posts[len(posts)-1].Hash
	}
	return view, nil
}

// archivedPosts returns the set of post hashes that are currently archived
// in the notebook for tag.
//
// Two kinds of entry are read, and precedence (not time) decides between
// them, because entries under different predicates can't be ordered:
//
//  1. Per-notebook entries (RelArchivedIn) for this tag. Replayed in log
//     order, so for each post the most recent one decides.
//  2. Global entries from when archiving was global (legacy "archived",
//     then RelArchived, also replayed in log order). They decide only for
//     posts with no per-notebook entry for this tag.
//
// So a post archived globally stays archived everywhere until it is
// unarchived in a notebook, which brings it back in that notebook only.
func (s *Service) archivedPosts(ctx context.Context, auth hatcheckclient.AuthContext, userID, tag string) (map[string]bool, error) {
	legacy, err := s.Hatcheck.RelationsByPredicate(ctx, auth, legacyRelArchived)
	if err != nil {
		return nil, err
	}
	global, err := s.Hatcheck.RelationsByPredicate(ctx, auth, RelArchived)
	if err != nil {
		return nil, err
	}
	perNotebook, err := s.Hatcheck.RelationsByPredicate(ctx, auth, RelArchivedIn)
	if err != nil {
		return nil, err
	}

	// Only the notebook owner's own entries count: anyone can record an
	// "archived" relation about any post, and must not be able to hide
	// someone else's.
	state := make(map[string]bool)
	for _, r := range append(legacy, global...) {
		if trusted(r, userID) {
			state[r.From] = r.To == ArchivedTrue
		}
	}
	for _, r := range perNotebook {
		if !trusted(r, userID) {
			continue
		}
		t, archived, ok := parseArchivedIn(r.To)
		if !ok || t != tag {
			continue
		}
		state[r.From] = archived
	}

	// Keep only what is archived now.
	archived := make(map[string]bool)
	for h, isArchived := range state {
		if isArchived {
			archived[h] = true
		}
	}
	return archived, nil
}

// SetArchived archives or unarchives the post with the given hash in the
// notebook for tag, by recording a relation on the post; the post itself is
// never modified. It is safe to repeat — the latest entry wins — and it
// leaves the post's state in every other notebook as it was.
func (s *Service) SetArchived(ctx context.Context, auth hatcheckclient.AuthContext, tag, hash string, archived bool) error {
	if err := s.Hatcheck.CreateRelation(ctx, auth, hash, RelArchivedIn, ArchivedInValue(tag, archived)); err != nil {
		return fmt.Errorf("recording archived state: %w", err)
	}
	return nil
}

// fetchPosts fetches the given posts from Hatcheck a few at a time,
// returning them in the same order as hashes.
func (s *Service) fetchPosts(ctx context.Context, auth hatcheckclient.AuthContext, hashes []string) []Post {
	posts := make([]Post, len(hashes))
	sem := make(chan struct{}, fetchConcurrency)
	var wg sync.WaitGroup
	for i, h := range hashes {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, h string) {
			defer wg.Done()
			defer func() { <-sem }()
			posts[i] = s.fetchPost(ctx, auth, h)
		}(i, h)
	}
	wg.Wait()
	return posts
}

// fetchPost retrieves a post's content and metadata, returning a Post
// marked Failed rather than erroring the whole view if either call fails —
// a load failure should be visible in the response, not silently dropped
// or allowed to break every other post in the stream.
func (s *Service) fetchPost(ctx context.Context, auth hatcheckclient.AuthContext, hash string) Post {
	content, contentErr := s.Hatcheck.Fetch(ctx, auth, hash)
	meta, metaErr := s.Hatcheck.ObjectMetaFor(ctx, auth, hash)
	if contentErr != nil || metaErr != nil {
		return Post{Hash: hash, Failed: true}
	}
	return Post{Hash: hash, Content: content, Created: meta.Created}
}

// SaveDocument writes content as the new document for tag: it resolves the
// tag's current document itself (rather than trusting a client-supplied
// "previous hash", which removes an entire class of client-side race),
// stashes the new content, repoints the user's own <user ID>/deep/notebook/<tag> at it, and — if a
// previous version existed — records a supersedes relation from the new
// version back to it. mergedHashes are the post hashes the client actually
// merged into this save (tracked client-side, since merging itself is a
// client-side textarea edit Deep has no visibility into) — one merged-from
// relation is recorded per hash, so the stream can later show which posts
// have been merged in.
func (s *Service) SaveDocument(ctx context.Context, auth hatcheckclient.AuthContext, tag, content string, mergedHashes []string) (Document, error) {
	userID, err := s.userID(ctx, auth)
	if err != nil {
		return Document{}, fmt.Errorf("identifying user: %w", err)
	}
	previousHash, err := s.currentDocumentHash(ctx, auth, userID, tag)
	if err != nil {
		return Document{}, fmt.Errorf("resolving previous document: %w", err)
	}

	stashed, err := s.Hatcheck.Stash(ctx, auth, content)
	if err != nil {
		return Document{}, fmt.Errorf("stashing document: %w", err)
	}

	// /name requires PermWrite; the caller's ambient capability is normally
	// a PermRead wildcard. Stash's own hash-scoped write capability for the
	// object just created is the one that satisfies this check.
	if err := s.Hatcheck.SetName(ctx, auth, NamespaceFor(userID), tag, stashed.Hash, stashed.Capability); err != nil {
		return Document{}, fmt.Errorf("pointing notebook name at new document: %w", err)
	}

	if previousHash != "" {
		if err := s.Hatcheck.CreateRelation(ctx, auth, stashed.Hash, RelSupersedes, previousHash); err != nil {
			// The document itself saved successfully — repointing the name
			// already succeeded above — so this isn't fatal to the save.
			// But without this relation, the old version will show up in
			// the stream like an ordinary post, so it's surfaced as an
			// error rather than silently swallowed.
			return Document{Hash: stashed.Hash, Content: content},
				fmt.Errorf("document saved, but recording its predecessor failed (the old version may reappear in the stream): %w", err)
		}
	}

	for _, sourceHash := range mergedHashes {
		if err := s.Hatcheck.CreateRelation(ctx, auth, stashed.Hash, RelMergedFrom, sourceHash); err != nil {
			// Same reasoning as above: the document itself saved fine, but
			// this post won't show as merged until this relation exists.
			return Document{Hash: stashed.Hash, Content: content},
				fmt.Errorf("document saved, but recording a merge from %s failed (it may not show as merged): %w", sourceHash, err)
		}
	}

	return Document{Hash: stashed.Hash, Content: content}, nil
}

// UncategorizedTag is the tag given to a quick-compose post that carries no
// tag of its own, so every post is reachable through some tag's stream.
const UncategorizedTag = "uncategorized"

// hashtagPattern matches an inline #hashtag: a # at the start of the text or
// after whitespace, followed by a word character. A Markdown heading such as
// "# Title" (# then a space) is therefore not a tag.
var hashtagPattern = regexp.MustCompile(`(^|\s)#[\p{L}\p{N}_-]+`)

// hasHashtag reports whether content mentions at least one inline #hashtag.
func hasHashtag(content string) bool {
	return hashtagPattern.MatchString(content)
}

// CreatePlainPost stashes a post from the quick-compose editor, which the
// user can use without opening (or even knowing) any particular tag first.
// Content that already mentions a tag is stashed exactly as given and shows
// up in that tag's stream, since tag membership is just a property of the
// content. Content with no tag at all gets #uncategorized appended, so it
// can still be found in that tag's stream instead of being unreachable.
func (s *Service) CreatePlainPost(ctx context.Context, auth hatcheckclient.AuthContext, content string) (Post, error) {
	if !hasHashtag(content) {
		content = strings.TrimRight(content, "\n") + "\n\n#" + UncategorizedTag
	}
	stashed, err := s.Hatcheck.Stash(ctx, auth, content)
	if err != nil {
		return Post{}, fmt.Errorf("stashing post: %w", err)
	}
	return Post{Hash: stashed.Hash, Content: content}, nil
}

// CreatePost stashes content as a new post tagged with tag, ensuring the
// tag is actually present in the content — Hatcheck only indexes tags it
// finds inline in the text, so a post created without the tag literally
// present wouldn't show up in its own tag's stream.
func (s *Service) CreatePost(ctx context.Context, auth hatcheckclient.AuthContext, tag, content string) (Post, error) {
	tagToken := "#" + tag
	hasTag := false
	for _, word := range strings.Fields(content) {
		if word == tagToken {
			hasTag = true
			break
		}
	}
	if !hasTag {
		content = strings.TrimRight(content, "\n") + "\n\n" + tagToken
	}

	stashed, err := s.Hatcheck.Stash(ctx, auth, content)
	if err != nil {
		return Post{}, fmt.Errorf("stashing post: %w", err)
	}
	return Post{Hash: stashed.Hash, Content: content}, nil
}
