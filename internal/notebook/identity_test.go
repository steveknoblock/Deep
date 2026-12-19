package notebook

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestIdentityCacheRemembersThenForgets(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	c := &identityCache{now: func() time.Time { return now }}

	if _, ok := c.get("jwt-1"); ok {
		t.Fatal("empty cache knew a session")
	}
	c.put("jwt-1", "u1")
	if id, ok := c.get("jwt-1"); !ok || id != "u1" {
		t.Errorf("get = %q, %v", id, ok)
	}
	if _, ok := c.get("jwt-2"); ok {
		t.Error("another session was answered with u1")
	}

	now = now.Add(identityTTL - time.Second)
	if _, ok := c.get("jwt-1"); !ok {
		t.Error("forgotten before the time limit")
	}
	now = now.Add(2 * time.Second)
	if _, ok := c.get("jwt-1"); ok {
		t.Error("still remembered after the time limit")
	}
}

func TestIdentityCacheIsBoundedAndHoldsNoTokens(t *testing.T) {
	c := &identityCache{}
	for i := 0; i < identityMaxSize*3; i++ {
		c.put(fmt.Sprintf("jwt-%d", i), "u")
	}
	if n := len(c.entries); n > identityMaxSize {
		t.Errorf("%d entries, limit %d", n, identityMaxSize)
	}
	for key := range c.entries {
		if strings.Contains(key, "jwt-") {
			t.Fatalf("cache holds a usable token: %q", key)
		}
	}
}
