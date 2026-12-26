package hatcheckclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

// Limits Hatcheck puts on one bulk read.
const (
	MaxBulkLog     = 500
	MaxBulkObjects = 100
)

// LogEntry is one line of Hatcheck's GET /bulk/log. Created and Payload are
// kept exactly as sent: a restore recognises an entry it already has by them.
type LogEntry struct {
	Op      string          `json:"op"`
	Created string          `json:"created"`
	Owner   string          `json:"owner,omitempty"`
	Origin  string          `json:"origin,omitempty"`
	Payload json.RawMessage `json:"payload"`
}

// BulkObject is one line of Hatcheck's POST /bulk/objects. Deferred means the
// response was full and the hash has to be asked for again.
type BulkObject struct {
	Hash     string `json:"hash"`
	Found    bool   `json:"found"`
	Content  string `json:"content"`
	Deferred bool   `json:"deferred,omitempty"`
	// Created and Tags are Hatcheck's records for the object; a share file
	// carries them.
	Created string   `json:"created,omitempty"`
	Tags    []string `json:"tags,omitempty"`
}

// BulkLog returns the log entries from position after, the position to
// continue from, and how many entries the log holds. A page may be empty
// before the end of the log, so keep going until next equals total.
func (c *Client) BulkLog(ctx context.Context, auth AuthContext, after int) (entries []LogEntry, next, total int, err error) {
	path := fmt.Sprintf("/bulk/log?after=%d&limit=%d", after, MaxBulkLog)
	res, err := c.doRequest(ctx, http.MethodGet, path, nil, auth, "")
	if err != nil {
		return nil, 0, 0, err
	}
	body, err := readAndCheck(res)
	if err != nil {
		return nil, 0, 0, err
	}
	next, errNext := strconv.Atoi(res.Header.Get("X-Hatcheck-Next"))
	total, errTotal := strconv.Atoi(res.Header.Get("X-Hatcheck-Total"))
	if errNext != nil || errTotal != nil {
		return nil, 0, 0, errors.New("hatcheckclient: bulk log response is missing its position headers")
	}
	err = eachLine(body, func(dec *json.Decoder) error {
		var e LogEntry
		if err := dec.Decode(&e); err != nil {
			return err
		}
		entries = append(entries, e)
		return nil
	})
	if err != nil {
		return nil, 0, 0, fmt.Errorf("hatcheckclient: malformed bulk log response: %w", err)
	}
	return entries, next, total, nil
}

// BulkObjects returns the content of up to MaxBulkObjects hashes. A hash
// that could not be read comes back with Found false.
func (c *Client) BulkObjects(ctx context.Context, auth AuthContext, hashes []string) ([]BulkObject, error) {
	body, err := json.Marshal(struct {
		Hashes []string `json:"hashes"`
	}{hashes})
	if err != nil {
		return nil, err
	}
	res, err := c.doRequest(ctx, http.MethodPost, "/bulk/objects", body, auth, "")
	if err != nil {
		return nil, err
	}
	out, err := readAndCheck(res)
	if err != nil {
		return nil, err
	}
	var objects []BulkObject
	err = eachLine(out, func(dec *json.Decoder) error {
		var o BulkObject
		if err := dec.Decode(&o); err != nil {
			return err
		}
		objects = append(objects, o)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("hatcheckclient: malformed bulk objects response: %w", err)
	}
	return objects, nil
}

// eachLine decodes an NDJSON body, one value per call of decode.
func eachLine(body []byte, decode func(*json.Decoder) error) error {
	dec := json.NewDecoder(bytes.NewReader(body))
	for {
		if err := decode(dec); err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
	}
}

// Restore sends one batch of a backup (NDJSON, header first) to Hatcheck's
// POST /restore and returns its report. query carries dry_run and the
// predicates Hatcheck needs.
func (c *Client) Restore(ctx context.Context, auth AuthContext, query url.Values, batch []byte) (json.RawMessage, error) {
	return c.sendBackup(ctx, auth, "/restore", query, batch)
}

// ImportBackup sends one batch of someone else's file to Hatcheck's
// POST /import/backup. query carries from and dry_run.
func (c *Client) ImportBackup(ctx context.Context, auth AuthContext, query url.Values, batch []byte) (json.RawMessage, error) {
	return c.sendBackup(ctx, auth, "/import/backup", query, batch)
}

func (c *Client) sendBackup(ctx context.Context, auth AuthContext, path string, query url.Values, batch []byte) (json.RawMessage, error) {
	res, err := c.doRequest(ctx, http.MethodPost, path+"?"+query.Encode(), batch, auth, "")
	if err != nil {
		return nil, err
	}
	body, err := readAndCheck(res)
	if err != nil {
		return nil, err
	}
	if !json.Valid(body) {
		return nil, errors.New("hatcheckclient: malformed response from " + path)
	}
	return body, nil
}
