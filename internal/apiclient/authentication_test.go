package apiclient

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/auth"
)

func authenticationTestSource(t *testing.T, handler http.HandlerFunc) *tokenSource {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := auth.NewClientWithResponses(server.URL+"/gateway/", auth.WithHTTPClient(server.Client()))
	if err != nil {
		t.Fatal(err)
	}
	return newTokenSource(client, "client +/%?&=", "secret:+/%?&=")
}

func TestAuthenticationGeneratedExchange(t *testing.T) {
	var requests atomic.Int32
	source := authenticationTestSource(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/gateway/v2/auth/token" {
			t.Errorf("unexpected token request: %s %s", r.Method, r.URL.Path)
		}
		id, secret, ok := r.BasicAuth()
		if !ok || id != "client +/%?&=" || secret != "secret:+/%?&=" {
			t.Error("Basic credentials were changed")
		}
		if r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			t.Error("token request did not use form encoding")
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if len(r.PostForm) != 1 || r.PostForm.Get("grant_type") != "client_credentials" {
			t.Errorf("unexpected form fields: %v", r.PostForm)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"test-token","expires_in":3600}`)
	})
	for range 2 {
		token, err := source.token(t.Context())
		if err != nil || token != "test-token" {
			t.Fatalf("token = %q, error = %v", token, err)
		}
	}
	if requests.Load() != 1 {
		t.Fatalf("got %d exchanges, want one cached exchange", requests.Load())
	}
}

func TestAuthenticationConcurrentColdAndExpiry(t *testing.T) {
	var requests atomic.Int32
	source := authenticationTestSource(t, func(w http.ResponseWriter, r *http.Request) {
		n := requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"access_token":"token-%d","expires_in":3600,"token_type":"bEaReR"}`, n)
	})
	var clock atomic.Int64
	clock.Store(time.Date(2026, time.December, 2, 0, 0, 0, 0, time.UTC).UnixNano())
	source.now = func() time.Time { return time.Unix(0, clock.Load()) }
	check := func(want string) {
		t.Helper()
		var wg sync.WaitGroup
		start := make(chan struct{})
		for range 32 {
			wg.Go(func() {
				<-start
				token, err := source.token(t.Context())
				if err != nil || token != want {
					t.Errorf("token = %q, error = %v; want %q", token, err, want)
				}
			})
		}
		close(start)
		wg.Wait()
	}
	check("token-1")
	clock.Add(int64(3590*time.Second - time.Nanosecond))
	check("token-1")
	clock.Add(int64(time.Nanosecond))
	check("token-2")
	if requests.Load() != 2 {
		t.Fatalf("got %d exchanges, want one cold and one refresh", requests.Load())
	}
}

func TestAuthenticationIndependentClients(t *testing.T) {
	var requests atomic.Int32
	newSource := func(value string) *tokenSource {
		return authenticationTestSource(t, func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"access_token":%q,"expires_in":3600}`, value)
		})
	}
	first, second := newSource("first-token"), newSource("second-token")
	for range 2 {
		for _, test := range []struct {
			source *tokenSource
			want   string
		}{{first, "first-token"}, {second, "second-token"}} {
			token, err := test.source.token(t.Context())
			if err != nil || token != test.want {
				t.Fatalf("token = %q, error = %v; want %q", token, err, test.want)
			}
		}
	}
	if requests.Load() != 2 {
		t.Fatalf("got %d exchanges, want independent client caches", requests.Load())
	}
}

func TestAuthenticationShortLivedTokenIsNotCached(t *testing.T) {
	var requests atomic.Int32
	source := authenticationTestSource(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"short-lived-token","expires_in":5}`)
	})
	for range 2 {
		if token, err := source.token(t.Context()); token != "short-lived-token" || err != nil {
			t.Fatalf("token = %q, error = %v", token, err)
		}
	}
	if requests.Load() != 2 {
		t.Fatal("token within the proactive refresh margin was cached")
	}
}

func TestAuthenticationRejectsTokenThatExpiredDuringExchange(t *testing.T) {
	var clock atomic.Int64
	clock.Store(time.Date(2026, time.December, 2, 0, 0, 0, 0, time.UTC).UnixNano())
	source := authenticationTestSource(t, func(w http.ResponseWriter, r *http.Request) {
		clock.Add(int64(5 * time.Second))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"expired-token","expires_in":5}`)
	})
	source.now = func() time.Time { return time.Unix(0, clock.Load()) }
	if token, err := source.token(t.Context()); token != "" || err == nil {
		t.Fatalf("expired token accepted: token = %q, error = %v", token, err)
	}
}

func TestAuthenticationInvalidHeaderTokenIsNotCached(t *testing.T) {
	for _, test := range []struct {
		name, body string
	}{
		{"CRLF", `{"access_token":"invalid\r\ntoken","expires_in":3600}`},
		{"DEL", `{"access_token":"invalid\u007ftoken","expires_in":3600}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			var requests atomic.Int32
			source := authenticationTestSource(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if requests.Add(1) == 1 {
					_, _ = io.WriteString(w, test.body)
					return
				}
				_, _ = io.WriteString(w, `{"access_token":"valid-token","expires_in":3600}`)
			})
			if token, err := source.token(t.Context()); token != "" || err == nil {
				t.Fatalf("invalid header token accepted: token = %q, error = %v", token, err)
			}
			for range 2 {
				if token, err := source.token(t.Context()); token != "valid-token" || err != nil {
					t.Fatalf("replacement token = %q, error = %v", token, err)
				}
			}
			if requests.Load() != 2 {
				t.Fatalf("got %d exchanges, want invalid token then cached valid replacement", requests.Load())
			}
		})
	}
}

func TestAuthenticationRejectsInvalidResponses(t *testing.T) {
	for _, test := range []struct {
		name, body, contentType string
		status                  int
	}{
		{"missing token", `{"expires_in":3600}`, "application/json", 200},
		{"empty token", `{"access_token":"","expires_in":3600}`, "application/json", 200},
		{"blank token", `{"access_token":"  ","expires_in":3600}`, "application/json", 200},
		{"missing expiry", `{"access_token":"sensitive-response"}`, "application/json", 200},
		{"zero expiry", `{"access_token":"sensitive-response","expires_in":0}`, "application/json", 200},
		{"negative expiry", `{"access_token":"sensitive-response","expires_in":-1}`, "application/json", 200},
		{"overflow expiry", `{"access_token":"sensitive-response","expires_in":9223372036854775807}`, "application/json", 200},
		{"wrong expiry type", `{"access_token":"sensitive-response","expires_in":"sensitive-response"}`, "application/json", 200},
		{"unsupported type", `{"access_token":"sensitive-response","expires_in":3600,"token_type":"sensitive-response"}`, "application/json", 200},
		{"empty type", `{"access_token":"sensitive-response","expires_in":3600,"token_type":""}`, "application/json", 200},
		{"malformed JSON", `{"access_token":"sensitive-response"`, "application/json", 200},
		{"non JSON", "sensitive-response", "text/html", 200},
		{"unauthorized", `{"code":"unauthenticated","message":"sensitive-response"}`, "application/json", 401},
		{"rate limited", `{"error":"sensitive-response"}`, "application/json", 429},
		{"unavailable", `{"code":"unavailable","message":"sensitive-response"}`, "application/json", 503},
		{"unexpected success", `{"access_token":"sensitive-response","expires_in":3600}`, "application/json", 201},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := authenticationTestSource(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", test.contentType)
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			token, err := source.token(t.Context())
			if token != "" || err == nil {
				t.Fatalf("invalid token response accepted: token = %q, error = %v", token, err)
			}
			var authErr *AuthError
			if !errors.As(err, &authErr) {
				t.Fatalf("error type = %T, want *AuthError", err)
			}
			for _, format := range []string{"%v", "%+v", "%#v"} {
				message := fmt.Sprintf(format, err)
				for _, secret := range []string{source.clientID, source.clientSecret, "sensitive-response", base64.StdEncoding.EncodeToString([]byte(source.clientID + ":" + source.clientSecret))} {
					if strings.Contains(message, secret) {
						t.Errorf("error format %s contains secret material", format)
					}
				}
			}
		})
	}
}

type authenticationResult struct {
	token string
	err   error
}

type authenticationWaitingContext struct {
	context.Context
	waiting chan struct{}
	once    sync.Once
}

func (c *authenticationWaitingContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.waiting) })
	return c.Context.Done()
}

func authenticationCall(source *tokenSource, ctx context.Context) <-chan authenticationResult {
	result := make(chan authenticationResult, 1)
	go func() {
		token, err := source.token(ctx)
		result <- authenticationResult{token, err}
	}()
	return result
}

func authenticationReceive[T any](t *testing.T, channel <-chan T) T {
	t.Helper()
	select {
	case result := <-channel:
		return result
	case <-time.After(5 * time.Second):
		t.Fatal("authentication operation did not complete")
		var zero T
		return zero
	}
}

func TestAuthenticationCanceledWaiterDoesNotCancelFetch(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var requests atomic.Int32
	source := authenticationTestSource(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"test-token","expires_in":3600}`)
	})
	unblock := sync.OnceFunc(func() { close(release) })
	t.Cleanup(unblock)
	leader := authenticationCall(source, t.Context())
	authenticationReceive(t, started)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	waiting := &authenticationWaitingContext{Context: ctx, waiting: make(chan struct{})}
	follower := authenticationCall(source, waiting)
	authenticationReceive(t, waiting.waiting)
	cancel()
	if result := authenticationReceive(t, follower); result.token != "" || !errors.Is(result.err, context.Canceled) {
		t.Fatalf("canceled waiter returned %+v", result)
	}
	select {
	case result := <-leader:
		t.Fatalf("waiter cancellation interrupted leader: %+v", result)
	default:
	}
	unblock()
	if result := authenticationReceive(t, leader); result.token != "test-token" || result.err != nil {
		t.Fatalf("leader returned %+v", result)
	}
	if requests.Load() != 1 {
		t.Fatalf("got %d exchanges, want one", requests.Load())
	}
}

func TestAuthenticationCanceledLeaderAllowsLiveWaitersToRetry(t *testing.T) {
	started, canceled := make(chan struct{}), make(chan struct{})
	var requests atomic.Int32
	source := authenticationTestSource(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if requests.Add(1) == 1 {
			close(started)
			<-r.Context().Done()
			close(canceled)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"replacement-token","expires_in":3600}`)
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	leader := authenticationCall(source, ctx)
	authenticationReceive(t, started)
	var followers []<-chan authenticationResult
	for range 8 {
		waiting := &authenticationWaitingContext{Context: t.Context(), waiting: make(chan struct{})}
		followers = append(followers, authenticationCall(source, waiting))
		authenticationReceive(t, waiting.waiting)
	}
	cancel()
	if result := authenticationReceive(t, leader); result.token != "" || !errors.Is(result.err, context.Canceled) {
		t.Fatalf("canceled leader returned %+v", result)
	}
	authenticationReceive(t, canceled)
	for _, follower := range followers {
		if result := authenticationReceive(t, follower); result.token != "replacement-token" || result.err != nil {
			t.Fatalf("live waiter returned %+v", result)
		}
	}
	if requests.Load() != 2 {
		t.Fatalf("got %d exchanges, want canceled fetch and one replacement", requests.Load())
	}
}

func TestAuthenticationBroadcastsExchangeFailure(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var requests atomic.Int32
	source := authenticationTestSource(t, func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			close(started)
		}
		<-release
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"code":"unauthenticated","message":"sensitive-response"}`)
	})
	unblock := sync.OnceFunc(func() { close(release) })
	t.Cleanup(unblock)
	leader := authenticationCall(source, t.Context())
	authenticationReceive(t, started)
	var followers []<-chan authenticationResult
	for range 8 {
		waiting := &authenticationWaitingContext{Context: t.Context(), waiting: make(chan struct{})}
		followers = append(followers, authenticationCall(source, waiting))
		authenticationReceive(t, waiting.waiting)
	}
	unblock()
	first := authenticationReceive(t, leader)
	if first.err == nil {
		t.Fatal("failed exchange returned no error")
	}
	for _, follower := range followers {
		if result := authenticationReceive(t, follower); result.token != "" || result.err != first.err {
			t.Fatalf("waiter did not receive the shared failure: %+v", result)
		}
	}
	if requests.Load() != 1 {
		t.Fatalf("got %d exchanges, want one broadcast failure", requests.Load())
	}
}

func TestAuthenticationCanceledBeforeFetch(t *testing.T) {
	var requests atomic.Int32
	source := authenticationTestSource(t, func(w http.ResponseWriter, r *http.Request) { requests.Add(1) })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	token, err := source.token(ctx)
	if token != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled request returned token = %q, error = %v", token, err)
	}
	if requests.Load() != 0 {
		t.Fatal("canceled caller started a token exchange")
	}
	ctx, cancel = context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	token, err = source.token(ctx)
	if token != "" || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expired request returned token = %q, error = %v", token, err)
	}
	if requests.Load() != 0 {
		t.Fatal("expired caller started a token exchange")
	}
}
