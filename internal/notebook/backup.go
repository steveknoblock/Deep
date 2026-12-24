package notebook

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/steveknoblock/Deep/internal/hatcheckclient"
)

// A backup file is what Hatcheck's POST /restore reads: a header line naming
// the account, then object lines and log entry lines. The browser assembles
// it from small requests, because a backup can hold tens of thousands of
// objects: BackupLog returns one page of the user's own log entries, and
// BackupObjects the content those entries refer to. Nothing is written to
// Hatcheck.

// The log operations a backup keeps. Hatcheck also shows an admin its access
// control entries, which hold signed tokens and must never reach a file.
const (
	opStash      = "stash"
	opCollection = "collection"
	opRelation   = "relation"
	opNameCreate = "name-create"
	opNameUpdate = "name-update"
)

// BackupEntry is one log entry ready for the backup file. Line is the whole
// file line, written here so the browser never re-encodes the entry; the
// other fields tell the browser where the line goes.
type BackupEntry struct {
	Op    string `json:"op"`
	Hash  string `json:"hash"`
	Label string `json:"label,omitempty"`
	Line  string `json:"line"`
}

// BackupPage is one page of the user's entries.
type BackupPage struct {
	User    string        `json:"user"`
	Entries []BackupEntry `json:"entries"`
	Next    int           `json:"next"`
	Total   int           `json:"total"`
	// LeftOut counts name entries outside the user's own area that are not
	// old Deep notebooks: a restore would refuse them.
	LeftOut int `json:"left_out"`
}

// BackupLog returns the user's own entries from one page of Hatcheck's log:
// those they made, or made before owners were recorded, and did not get from
// an import or share.
func (s *Service) BackupLog(ctx context.Context, auth hatcheckclient.AuthContext, after int) (*BackupPage, error) {
	userID, err := s.userID(ctx, auth)
	if err != nil {
		return nil, fmt.Errorf("identifying user: %w", err)
	}
	entries, next, total, err := s.Hatcheck.BulkLog(ctx, auth, after)
	if err != nil {
		return nil, fmt.Errorf("reading the log: %w", err)
	}

	page := &BackupPage{User: userID, Entries: []BackupEntry{}, Next: next, Total: total}
	old := oldNotebooks{s: s, auth: auth, userID: userID}
	for _, e := range entries {
		if e.Origin != "" || (e.Owner != "" && e.Owner != userID) {
			continue
		}
		var p struct {
			Hash  string `json:"hash"`
			Label string `json:"label"`
		}
		switch e.Op {
		case opStash, opCollection, opRelation, opNameCreate, opNameUpdate:
		default:
			continue
		}
		if err := json.Unmarshal(e.Payload, &p); err != nil || p.Hash == "" {
			return nil, fmt.Errorf("log entry dated %s has no usable payload", e.Created)
		}

		out := BackupEntry{Op: e.Op, Hash: p.Hash}
		if e.Op == opNameCreate || e.Op == opNameUpdate {
			out.Label = p.Label
			if !strings.HasPrefix(p.Label, userID+"/") {
				label, keep, isNotebook, err := old.rename(ctx, p.Label)
				if err != nil {
					return nil, fmt.Errorf("reading notebook names: %w", err)
				}
				if !isNotebook {
					page.LeftOut++
				}
				if !keep {
					continue
				}
				out.Label = label
				e.Payload, err = json.Marshal(struct {
					Label string `json:"label"`
					Hash  string `json:"hash"`
				}{label, p.Hash})
				if err != nil {
					return nil, err
				}
			}
		}
		if out.Line, err = entryLine(e); err != nil {
			return nil, err
		}
		page.Entries = append(page.Entries, out)
	}
	return page, nil
}

// entryLine writes a log entry as a backup file line. HTML escaping is off so
// the payload keeps the bytes Hatcheck sent.
func entryLine(e hatcheckclient.LogEntry) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	err := enc.Encode(struct {
		Kind  string                  `json:"kind"`
		Entry hatcheckclient.LogEntry `json:"entry"`
	}{"entry", e})
	if err != nil {
		return "", fmt.Errorf("writing log entry dated %s: %w", e.Created, err)
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// oldNotebooks moves notebook names from the shared namespaces, which a
// restore would refuse, under the user's own. It follows the precedence
// documentNames reads with: the user's own name, then Namespace, then
// LegacyNamespace. The name lists are read only if an old name turns up.
type oldNotebooks struct {
	s           *Service
	auth        hatcheckclient.AuthContext
	userID      string
	own, shared map[string]bool
}

// rename reports whether fullLabel is an old notebook name, whether the
// backup should keep it, and the name to keep it under.
func (o *oldNotebooks) rename(ctx context.Context, fullLabel string) (label string, keep, isNotebook bool, err error) {
	tag, isShared := strings.CutPrefix(fullLabel, Namespace+"/")
	isLegacy := false
	if !isShared {
		tag, isLegacy = strings.CutPrefix(fullLabel, LegacyNamespace+"/")
	}
	if !isShared && !isLegacy {
		return "", false, false, nil
	}
	if o.own == nil {
		if o.own, err = o.tags(ctx, NamespaceFor(o.userID)); err != nil {
			return "", false, true, err
		}
		if o.shared, err = o.tags(ctx, Namespace); err != nil {
			o.own = nil
			return "", false, true, err
		}
	}
	if o.own[tag] || (isLegacy && o.shared[tag]) {
		return "", false, true, nil // a newer name for this notebook wins
	}
	return NamespaceFor(o.userID) + "/" + tag, true, true, nil
}

func (o *oldNotebooks) tags(ctx context.Context, namespace string) (map[string]bool, error) {
	names, err := o.s.Hatcheck.Names(ctx, o.auth, namespace)
	if err != nil {
		return nil, err
	}
	tags := make(map[string]bool, len(names))
	for _, n := range names {
		tags[n.Label] = true
	}
	return tags, nil
}

// BackupObjects returns the content of one batch of hashes, at most
// hatcheckclient.MaxBulkObjects.
func (s *Service) BackupObjects(ctx context.Context, auth hatcheckclient.AuthContext, hashes []string) ([]hatcheckclient.BulkObject, error) {
	objects, err := s.Hatcheck.BulkObjects(ctx, auth, hashes)
	if err != nil {
		return nil, fmt.Errorf("reading objects: %w", err)
	}
	return objects, nil
}
