package hatcheckclient

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

var testAuth = AuthContext{SessionJWT: "jwt", CapabilityToken: "cap"}

// instant returns a client whose waits are recorded instead of slept.
func instant(url string) (*Client, *[]time.Duration) {
	var waits []time.Duration
	c := New(url)
	c.sleep = func(ctx context.Context, d time.Duration) error {
		waits = append(waits, d)
		return ctx.Err()
	}
	return c, &waits
}

func TestAppKeySentOnlyWhenSet(t *testing.T) {
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Header.Get("X-App-Key"))
		mu.Unlock()
		io.WriteString(w, "ok")
	}))
	defer srv.Close()

	if _, err := New(srv.URL).Fetch(context.Background(), testAuth, "h"); err != nil {
		t.Fatal(err)
	}
	if _, err := New(srv.URL).WithAppKey("secret-key-123456").Fetch(context.Background(), testAuth, "h"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "" || got[1] != "secret-key-123456" {
		t.Errorf("X-App-Key headers = %q, want [\"\" \"secret-key-123456\"]", got)
	}
}

func TestRetriesAfter429WithBodyIntact(t *testing.T) {
	attempts := 0
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		if attempts < 3 {
			w.Header().Set("Retry-After", "2")
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, `{"hash":"abc","capability":{}}`)
	}))
	defer srv.Close()

	c, waits := instant(srv.URL)
	res, err := c.Stash(context.Background(), testAuth, "hello post")
	if err != nil {
		t.Fatal(err)
	}
	if res.Hash != "abc" || attempts != 3 {
		t.Errorf("hash %q after %d attempts, want abc after 3", res.Hash, attempts)
	}
	for i, b := range bodies {
		if b != "hello post" {
			t.Errorf("attempt %d sent body %q", i+1, b)
		}
	}
	if len(*waits) != 2 || (*waits)[0] != 2*time.Second {
		t.Errorf("waits = %v, want two waits of 2s", *waits)
	}
}

func TestRetryWaitIsBounded(t *testing.T) {
	for retryAfter, want := range map[string]time.Duration{
		"":    time.Second,
		"0":   time.Second,
		"1":   time.Second,
		"3":   3 * time.Second,
		"30":  5 * time.Second,
		"abc": time.Second,
	} {
		res := &http.Response{Header: http.Header{}}
		if retryAfter != "" {
			res.Header.Set("Retry-After", retryAfter)
		}
		if got := retryWait(res); got != want {
			t.Errorf("Retry-After %q: wait %v, want %v", retryAfter, got, want)
		}
	}
}

func TestGivesUpAfterMaxRetries(t *testing.T) {
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		w.Header().Set("Retry-After", "1")
		http.Error(w, "too many requests", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c, _ := instant(srv.URL)
	_, err := c.Fetch(context.Background(), testAuth, "h")
	var se *StatusError
	if !errors.As(err, &se) || se.Code != http.StatusTooManyRequests {
		t.Fatalf("err = %v, want a 429 StatusError", err)
	}
	if attempts != 1+DefaultMaxRetries {
		t.Errorf("%d attempts, want %d", attempts, 1+DefaultMaxRetries)
	}

	attempts = 0
	c.MaxRetries = 0
	c.Fetch(context.Background(), testAuth, "h")
	if attempts != 1 {
		t.Errorf("with MaxRetries 0: %d attempts, want 1", attempts)
	}
}

func TestOtherErrorsAreNotRetried(t *testing.T) {
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		http.Error(w, "nope", http.StatusForbidden)
	}))
	defer srv.Close()
	c, waits := instant(srv.URL)
	c.Fetch(context.Background(), testAuth, "h")
	if attempts != 1 || len(*waits) != 0 {
		t.Errorf("%d attempts and %d waits for a 403, want 1 and 0", attempts, len(*waits))
	}
}

func TestCancelledWhileWaiting(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "too many requests", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	c := New(srv.URL)
	c.sleep = func(ctx context.Context, d time.Duration) error {
		cancel()
		return ctx.Err()
	}
	if _, err := c.Fetch(ctx, testAuth, "h"); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

// A rejected app key is Deep's setup problem. It must not come back as a 401,
// which the browser reads as an expired session and signs the user out.
func TestRejectedAppKeyIsNotASessionError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unknown app key", http.StatusUnauthorized)
	}))
	defer srv.Close()
	_, err := New(srv.URL).WithAppKey("wrong-key-123456789").Fetch(context.Background(), testAuth, "h")
	var se *StatusError
	if !errors.As(err, &se) {
		t.Fatalf("err = %v, want a StatusError", err)
	}
	if se.Code != http.StatusBadGateway || !strings.Contains(se.Body, "HATCHECK_APP_KEY") {
		t.Errorf("got %d %q, want 502 naming HATCHECK_APP_KEY", se.Code, se.Body)
	}

	// A genuine expired session is still a 401.
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "invalid or expired session", http.StatusUnauthorized)
	}))
	defer srv2.Close()
	_, err = New(srv2.URL).Fetch(context.Background(), testAuth, "h")
	if !errors.As(err, &se) || se.Code != http.StatusUnauthorized {
		t.Errorf("expired session: err = %v, want a 401 StatusError", err)
	}
}

func TestWhoAmI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/whoami" || r.Header.Get("Authorization") != "Bearer jwt" {
			http.Error(w, "unexpected", http.StatusBadRequest)
			return
		}
		io.WriteString(w, `{"user_id":"u1","email":"a@example.com","app":"deep"}`)
	}))
	defer srv.Close()
	id, err := New(srv.URL).WhoAmI(context.Background(), testAuth)
	if err != nil || id != "u1" {
		t.Errorf("WhoAmI = %q, %v; want u1", id, err)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "invalid or expired session", http.StatusUnauthorized)
	}))
	defer bad.Close()
	_, err = New(bad.URL).WhoAmI(context.Background(), testAuth)
	var se *StatusError
	if !errors.As(err, &se) || se.Code != http.StatusUnauthorized {
		t.Errorf("err = %v, want a 401 StatusError (an expired session must still sign the user out)", err)
	}
}
