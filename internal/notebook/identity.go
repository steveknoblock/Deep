package notebook

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"github.com/steveknoblock/Deep/internal/hatcheckclient"
)

// How long a user ID learned from Hatcheck is remembered, and how many
// sessions are remembered at once. A session's user never changes, so the
// time limit only bounds how long a signed-out session's entry lingers; the
// size limit keeps a busy server from growing the table without end.
const (
	identityTTL     = 10 * time.Minute
	identityMaxSize = 1024
)

// identityCache remembers which user a session belongs to, so Deep asks
// Hatcheck "who is this?" once per session rather than once per request.
// Sessions are keyed by a hash, so the cache never holds a usable token.
type identityCache struct {
	mu      sync.Mutex
	entries map[string]identityEntry
	now     func() time.Time // replaced in tests
}

type identityEntry struct {
	userID  string
	expires time.Time
}

func sessionKey(jwt string) string {
	sum := sha256.Sum256([]byte(jwt))
	return hex.EncodeToString(sum[:])
}

func (c *identityCache) get(jwt string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[sessionKey(jwt)]
	if !ok || !c.clock().Before(e.expires) {
		return "", false
	}
	return e.userID, true
}

func (c *identityCache) put(jwt, userID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil || len(c.entries) >= identityMaxSize {
		// Start over rather than track recency: relearning a user ID costs
		// one request, and this happens only under heavy use.
		c.entries = make(map[string]identityEntry)
	}
	c.entries[sessionKey(jwt)] = identityEntry{userID: userID, expires: c.clock().Add(identityTTL)}
}

func (c *identityCache) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// userID returns the signed-in user's ID as Hatcheck knows it. It asks
// Hatcheck rather than reading it from the browser's capability, because
// Deep cannot check a capability's signature and must not let a caller name
// themselves someone else.
func (s *Service) userID(ctx context.Context, auth hatcheckclient.AuthContext) (string, error) {
	if id, ok := s.identities.get(auth.SessionJWT); ok {
		return id, nil
	}
	id, err := s.Hatcheck.WhoAmI(ctx, auth)
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", errors.New("notebook: Hatcheck did not say who the signed-in user is")
	}
	s.identities.put(auth.SessionJWT, id)
	return id, nil
}
