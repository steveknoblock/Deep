// Package hatcheckclient is a thin HTTP client for Hatcheck's web API.
//
// Deep holds no credentials of its own and authenticates nothing itself —
// every call here takes an AuthContext carrying the session JWT and
// capability token the browser already obtained by logging into Hatcheck
// directly. Deep's job is orchestration on top of Hatcheck's primitives,
// not identity or access control, which stay entirely Hatcheck's concern.
package hatcheckclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// AuthContext carries the caller's identity through to Hatcheck. SessionJWT
// is required for every call. CapabilityToken is the ambient capability the
// caller holds — typically a wildcard read capability from login — and is
// used for any call that doesn't need a more specific one.
type AuthContext struct {
	SessionJWT      string
	CapabilityToken string
}

// Rate-limit handling. Hatcheck answers 429 with a Retry-After header when a
// caller is over its limit, before it has done anything with the request, so
// waiting and sending the same request again is safe, writes included.
const (
	// DefaultMaxRetries is how many times a request refused with 429 is sent
	// again before the 429 is passed on as an error.
	DefaultMaxRetries = 3
	// maxRetryWait caps one wait, whatever Retry-After says, so a page load
	// is slowed rather than stalled.
	maxRetryWait = 5 * time.Second
)

// appKeyHeader names the header Deep identifies itself with. It says only
// which application is calling, so Hatcheck can count rate limits for Deep
// apart from other applications. It grants no access: the user's session
// and capability still decide that.
const appKeyHeader = "X-App-Key"

// Client talks to a single Hatcheck server over HTTP.
type Client struct {
	BaseURL string
	HTTP    *http.Client
	// AppKey is Deep's key from Hatcheck's HATCHECK_APP_KEYS setting. Empty
	// means calls are made as "direct", sharing that rate limit allowance.
	AppKey string
	// MaxRetries is how many times a 429 is retried (default 3, 0 for none).
	MaxRetries int

	// sleep waits for d or until ctx is done. Replaced in tests.
	sleep func(ctx context.Context, d time.Duration) error
}

// New creates a Client for the given Hatcheck base URL (e.g.
// "http://localhost:8090"), with no trailing slash expected.
func New(baseURL string) *Client {
	return &Client{
		BaseURL:    baseURL,
		HTTP:       &http.Client{},
		MaxRetries: DefaultMaxRetries,
		sleep:      sleepContext,
	}
}

// WithAppKey sets the key Deep identifies itself to Hatcheck with and
// returns the client.
func (c *Client) WithAppKey(key string) *Client {
	c.AppKey = key
	return c
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// retryWait is how long to wait before retrying a 429: what Retry-After
// asks for (whole seconds), at least one second, at most maxRetryWait.
func retryWait(res *http.Response) time.Duration {
	wait := time.Second
	if secs, err := strconv.Atoi(strings.TrimSpace(res.Header.Get("Retry-After"))); err == nil && secs > 1 {
		wait = time.Duration(secs) * time.Second
	}
	if wait > maxRetryWait {
		wait = maxRetryWait
	}
	return wait
}

// ObjectMeta mirrors Hatcheck's GET /object-meta response.
type ObjectMeta struct {
	Kind    string   `json:"kind"`
	Created string   `json:"created"`
	Tags    []string `json:"tags,omitempty"`
}

// NameEntry mirrors one entry of Hatcheck's GET /names response.
type NameEntry struct {
	Label string `json:"label"`
	Hash  string `json:"hash"`
	Kind  string `json:"kind,omitempty"`
	// Origin is set if the name was last changed by an import or share.
	Origin string `json:"origin,omitempty"`
}

// Relation mirrors a single Hatcheck relation, as returned by GET /relations.
type Relation struct {
	Hash string `json:"hash"`
	From string `json:"from"`
	Rel  string `json:"rel"`
	To   string `json:"to"`
	// Owner is the user who recorded the relation, set by Hatcheck. Empty
	// means it was recorded before owners were kept (or by the local command
	// line), which Deep treats as trusted history.
	Owner string `json:"owner,omitempty"`
	// Origin is set if the relation arrived through an import or share. The
	// importer is recorded as its owner, so Owner alone can't tell.
	Origin string `json:"origin,omitempty"`
}

// StashResult mirrors Hatcheck's POST /stash response. Capability is the
// hash-scoped write capability Hatcheck issues for the object just created —
// callers that need to write-protect a follow-up call (e.g. SetName) should
// pass this through as that call's capability override, not the ambient one.
type StashResult struct {
	Hash       string          `json:"hash"`
	Capability json.RawMessage `json:"capability"`
}

// doRequest performs an HTTP request against Hatcheck, attaching the given
// auth. If capabilityOverride is non-empty, it's used as X-Capability-Token
// instead of auth.CapabilityToken — needed for calls like SetName that
// require a specific object-scoped capability rather than the caller's
// ambient one.
//
// A request Hatcheck refuses with 429 is sent again after the wait
// Retry-After asks for, up to MaxRetries times. If it is still refused, the
// 429 response is returned like any other and surfaces as a StatusError.
func (c *Client) doRequest(ctx context.Context, method, path string, body []byte, auth AuthContext, capabilityOverride string) (*http.Response, error) {
	if auth.SessionJWT == "" {
		return nil, fmt.Errorf("hatcheckclient: missing session JWT")
	}
	capToken := auth.CapabilityToken
	if capabilityOverride != "" {
		capToken = capabilityOverride
	}
	sleep := c.sleep
	if sleep == nil {
		sleep = sleepContext
	}

	for attempt := 0; ; attempt++ {
		// A new request each time: the body reader is used up by an attempt.
		req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+auth.SessionJWT)
		if capToken != "" {
			req.Header.Set("X-Capability-Token", capToken)
		}
		if c.AppKey != "" {
			req.Header.Set(appKeyHeader, c.AppKey)
		}

		res, err := c.HTTP.Do(req)
		if err != nil {
			return nil, err
		}
		if res.StatusCode != http.StatusTooManyRequests || attempt >= c.MaxRetries {
			return res, nil
		}

		wait := retryWait(res)
		io.Copy(io.Discard, res.Body)
		res.Body.Close()
		if err := sleep(ctx, wait); err != nil {
			return nil, err
		}
	}
}

// StatusError is returned when Hatcheck answers with a non-2xx status. It
// keeps the status code so callers can tell "Hatcheck rejected this session"
// (401/403) from "Hatcheck couldn't be reached or failed" — wrapping the
// error with %w preserves it for errors.As.
type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("hatcheck returned %d: %s", e.Code, e.Body)
}

// readAndCheck reads the full response body and returns an error if the
// status code isn't 2xx, including the body text (Hatcheck's handlers
// return plain-text error messages) for context.
func readAndCheck(res *http.Response) ([]byte, error) {
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		// Hatcheck refuses a key it does not know with 401, which the
		// browser reads as "your session expired" and signs the user out.
		// The fault is Deep's setup, not the user's session, so report it
		// as an upstream failure (502) that says what to fix.
		if res.StatusCode == http.StatusUnauthorized && strings.HasPrefix(string(body), "unknown app key") {
			return nil, &StatusError{
				Code: http.StatusBadGateway,
				Body: "Hatcheck does not accept Deep's app key; check HATCHECK_APP_KEY in Deep's settings against HATCHECK_APP_KEYS in Hatcheck's",
			}
		}
		return nil, &StatusError{Code: res.StatusCode, Body: string(body)}
	}
	return body, nil
}

// Stash stores content as a new CAS object and returns its hash plus the
// hash-scoped write capability Hatcheck issues for it.
func (c *Client) Stash(ctx context.Context, auth AuthContext, content string) (StashResult, error) {
	res, err := c.doRequest(ctx, http.MethodPost, "/stash", []byte(content), auth, "")
	if err != nil {
		return StashResult{}, err
	}
	body, err := readAndCheck(res)
	if err != nil {
		return StashResult{}, err
	}
	var result StashResult
	if err := json.Unmarshal(body, &result); err != nil {
		return StashResult{}, fmt.Errorf("hatcheckclient: malformed stash response: %w", err)
	}
	return result, nil
}

// Fetch retrieves the raw content of an object by hash.
func (c *Client) Fetch(ctx context.Context, auth AuthContext, hash string) (string, error) {
	res, err := c.doRequest(ctx, http.MethodGet, "/fetch?hash="+url.QueryEscape(hash), nil, auth, "")
	if err != nil {
		return "", err
	}
	body, err := readAndCheck(res)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// ObjectMetaFor retrieves per-hash metadata (kind, creation time, tags).
func (c *Client) ObjectMetaFor(ctx context.Context, auth AuthContext, hash string) (ObjectMeta, error) {
	res, err := c.doRequest(ctx, http.MethodGet, "/object-meta?hash="+url.QueryEscape(hash), nil, auth, "")
	if err != nil {
		return ObjectMeta{}, err
	}
	body, err := readAndCheck(res)
	if err != nil {
		return ObjectMeta{}, err
	}
	var meta ObjectMeta
	if err := json.Unmarshal(body, &meta); err != nil {
		return ObjectMeta{}, fmt.Errorf("hatcheckclient: malformed object-meta response: %w", err)
	}
	return meta, nil
}

// QueryTag returns the hashes tagged with the given tag, leaving out content
// that only arrived through an import or share (own=1), so that someone
// else's posts never appear among the user's own.
func (c *Client) QueryTag(ctx context.Context, auth AuthContext, tag string) ([]string, error) {
	path := "/query?index=tag&own=1&key=" + url.QueryEscape(tag)
	res, err := c.doRequest(ctx, http.MethodGet, path, nil, auth, "")
	if err != nil {
		return nil, err
	}
	body, err := readAndCheck(res)
	if err != nil {
		return nil, err
	}
	var hashes []string
	if err := json.Unmarshal(body, &hashes); err != nil {
		return nil, fmt.Errorf("hatcheckclient: malformed query response: %w", err)
	}
	return hashes, nil
}

// Tags lists every tag on the user's own content (own=1), leaving out tags
// that only arrived through an import or share.
func (c *Client) Tags(ctx context.Context, auth AuthContext) ([]string, error) {
	res, err := c.doRequest(ctx, http.MethodGet, "/tags?own=1", nil, auth, "")
	if err != nil {
		return nil, err
	}
	body, err := readAndCheck(res)
	if err != nil {
		return nil, err
	}
	var tags []string
	if err := json.Unmarshal(body, &tags); err != nil {
		return nil, fmt.Errorf("hatcheckclient: malformed tags response: %w", err)
	}
	return tags, nil
}

// Names lists every name in the given namespace.
func (c *Client) Names(ctx context.Context, auth AuthContext, namespace string) ([]NameEntry, error) {
	path := "/names?namespace=" + url.QueryEscape(namespace)
	res, err := c.doRequest(ctx, http.MethodGet, path, nil, auth, "")
	if err != nil {
		return nil, err
	}
	body, err := readAndCheck(res)
	if err != nil {
		return nil, err
	}
	var names []NameEntry
	if err := json.Unmarshal(body, &names); err != nil {
		return nil, fmt.Errorf("hatcheckclient: malformed names response: %w", err)
	}
	return names, nil
}

// SetName points namespace/label at hash, creating or updating it as needed.
// capability must be the hash-scoped write capability for hash — typically
// the one returned by the Stash call that produced it — since /name requires
// PermWrite and the caller's ambient capability is usually read-only.
func (c *Client) SetName(ctx context.Context, auth AuthContext, namespace, label, hash string, capability json.RawMessage) error {
	path := fmt.Sprintf("/name?namespace=%s&label=%s&hash=%s",
		url.QueryEscape(namespace), url.QueryEscape(label), url.QueryEscape(hash))
	res, err := c.doRequest(ctx, http.MethodPost, path, nil, auth, string(capability))
	if err != nil {
		return err
	}
	_, err = readAndCheck(res)
	return err
}

// WhoAmI asks Hatcheck which user the session belongs to and returns the
// user's ID. Hatcheck has verified the session, so the answer can be
// trusted, unlike anything the browser claims about itself.
func (c *Client) WhoAmI(ctx context.Context, auth AuthContext) (string, error) {
	res, err := c.doRequest(ctx, http.MethodGet, "/whoami", nil, auth, "")
	if err != nil {
		return "", err
	}
	body, err := readAndCheck(res)
	if err != nil {
		return "", err
	}
	var parsed struct {
		UserID string `json:"user_id"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("hatcheckclient: malformed whoami response: %w", err)
	}
	return parsed.UserID, nil
}

// Relations returns every relation with the given hash on either end.
func (c *Client) Relations(ctx context.Context, auth AuthContext, hash string) (outgoing, incoming []Relation, err error) {
	path := "/relations?hash=" + url.QueryEscape(hash)
	res, reqErr := c.doRequest(ctx, http.MethodGet, path, nil, auth, "")
	if reqErr != nil {
		return nil, nil, reqErr
	}
	body, readErr := readAndCheck(res)
	if readErr != nil {
		return nil, nil, readErr
	}
	var parsed struct {
		Outgoing []Relation `json:"outgoing"`
		Incoming []Relation `json:"incoming"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, nil, fmt.Errorf("hatcheckclient: malformed relations response: %w", err)
	}
	return parsed.Outgoing, parsed.Incoming, nil
}

// RelationsByPredicate returns every relation in Hatcheck's log with the
// given predicate, in the order they were recorded, from a single request
// (GET /relations?rel=). Order matters to callers that treat a predicate as
// a toggle: for a given From, the last entry wins.
func (c *Client) RelationsByPredicate(ctx context.Context, auth AuthContext, rel string) ([]Relation, error) {
	path := "/relations?rel=" + url.QueryEscape(rel)
	res, err := c.doRequest(ctx, http.MethodGet, path, nil, auth, "")
	if err != nil {
		return nil, err
	}
	body, err := readAndCheck(res)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Relations []Relation `json:"relations"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("hatcheckclient: malformed relations response: %w", err)
	}
	return parsed.Relations, nil
}

// CreateRelation records a new relation. Hatcheck's /relation endpoint
// doesn't check capability at all, so no capability override is needed here.
func (c *Client) CreateRelation(ctx context.Context, auth AuthContext, from, rel, to string) error {
	body, err := json.Marshal(struct {
		From string `json:"from"`
		Rel  string `json:"rel"`
		To   string `json:"to"`
	}{From: from, Rel: rel, To: to})
	if err != nil {
		return err
	}
	res, err := c.doRequest(ctx, http.MethodPost, "/relation", body, auth, "")
	if err != nil {
		return err
	}
	_, err = readAndCheck(res)
	return err
}
