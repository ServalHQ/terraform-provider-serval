package apiclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
)

func TestClientGeneratedAuthenticationAndPAPI(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		if got := r.Header.Get("User-Agent"); got != "terraform-provider-serval/test" {
			t.Errorf("User-Agent = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/prefix/v2/auth/token":
			id, secret, ok := r.BasicAuth()
			if !ok || id != "synthetic-client" || secret != "synthetic-secret" || r.Method != http.MethodPost {
				t.Error("token request did not use configured Basic authentication")
			}
			if err := r.ParseForm(); err != nil || r.PostForm.Get("grant_type") != "client_credentials" || len(r.PostForm) != 1 {
				t.Errorf("unexpected token form: %v, %v", r.PostForm, err)
			}
			_, _ = io.WriteString(w, `{"access_token":"synthetic-access-token","token_type":"Bearer","expires_in":3600}`)
		case "/prefix/v2/tags/tag-1":
			if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer synthetic-access-token" {
				t.Error("generated GetTag request did not use the exchanged token")
			}
			_, _ = io.WriteString(w, `{"data":{"id":"tag-1","name":"example"}}`)
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client := integrationClient(t, Config{
		BaseURL: server.URL + "/prefix", ClientID: "synthetic-client", ClientSecret: "synthetic-secret",
		UserAgent: "terraform-provider-serval/test", Transport: server.Client().Transport,
	})
	for range 2 {
		response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetTagWithResponse(context.Background(), "tag-1")
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode() != http.StatusOK || response.JSON200 == nil || response.JSON200.Data == nil {
			t.Fatalf("generated response was not decoded: %#v", response)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if got := strings.Join(paths, ","); got != "/prefix/v2/auth/token,/prefix/v2/tags/tag-1,/prefix/v2/tags/tag-1" {
		t.Fatalf("request sequence = %s", got)
	}
}

func TestClientBearerPrecedenceAndEnvironmentIsolation(t *testing.T) {
	for key, value := range map[string]string{
		"SERVAL_BASE_URL": "https://environment.invalid/", "SERVAL_CLIENT_ID": "environment-client",
		"SERVAL_CLIENT_SECRET": "environment-secret", "SERVAL_BEARER_TOKEN": "environment-token",
	} {
		t.Setenv(key, value)
	}
	var calls atomic.Int32
	transport := integrationRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if r.URL.String() != "https://public.api.serval.com/v2/tags/tag-1" {
			t.Errorf("request URL = %s", r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer configured-token" {
			t.Error("configured bearer token did not take precedence")
		}
		return integrationResponse(r, http.StatusOK, `{}`), nil
	})
	client := integrationClient(t, Config{
		BearerToken: "configured-token", ClientID: "ignored-client", ClientSecret: "ignored-secret", Transport: transport,
	})
	if _, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetTagWithResponse(context.Background(), "tag-1"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("request count = %d, want 1 without token exchange", calls.Load())
	}
	if _, err := New(Config{Transport: transport}); err == nil {
		t.Fatal("environment credentials were used despite empty Config")
	}
}

func TestClientConfigurationValidation(t *testing.T) {
	negative := -1
	for _, test := range []struct {
		name   string
		config Config
	}{
		{"missing_credentials", Config{}},
		{"missing_secret", Config{ClientID: "client"}},
		{"missing_client_id", Config{ClientSecret: "secret"}},
		{"relative_url", Config{BaseURL: "/relative", BearerToken: "token"}},
		{"missing_host", Config{BaseURL: "https:///path", BearerToken: "token"}},
		{"unsupported_scheme", Config{BaseURL: "ftp://example.com", BearerToken: "token"}},
		{"url_credentials", Config{BaseURL: "https://client:secret@example.com", BearerToken: "token"}},
		{"url_query", Config{BaseURL: "https://example.com?secret=raw-query-secret", BearerToken: "token"}},
		{"url_fragment", Config{BaseURL: "https://example.com#fragment", BearerToken: "token"}},
		{"negative_timeout", Config{BearerToken: "token", Timeout: -time.Second}},
		{"negative_retries", Config{BearerToken: "token", MaxRetries: &negative}},
		{"negative_retry_min", Config{BearerToken: "token", RetryWaitMin: -time.Second}},
		{"negative_retry_max", Config{BearerToken: "token", RetryWaitMax: -time.Second}},
		{"inverted_retry_bounds", Config{BearerToken: "token", RetryWaitMin: time.Second, RetryWaitMax: time.Millisecond}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := New(test.config); err == nil {
				t.Fatal("invalid configuration accepted")
			} else if strings.Contains(err.Error(), "raw-query-secret") || strings.Contains(err.Error(), "client:secret") {
				t.Fatalf("configuration error exposed credentials or query: %v", err)
			}
		})
	}
	for _, config := range []Config{
		{BearerToken: "token"},
		{BearerToken: "token", ClientID: "partial-credentials-ignored"},
		{ClientID: "client", ClientSecret: "secret"},
		{BaseURL: "http://localhost/prefix/", BearerToken: "token"},
	} {
		if _, err := New(config); err != nil {
			t.Fatalf("valid configuration rejected: %v", err)
		}
	}
}

func TestClientRetryStatusMatrixPreservesGeneratedResponses(t *testing.T) {
	for _, status := range []int{200, 400, 401, 403, 404, 408, 409, 429, 500, 501, 502, 503, 504} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var calls atomic.Int32
			body := `{"message":"synthetic-final-response"}`
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Request-ID", "synthetic-request-id")
				w.WriteHeader(status)
				_, _ = io.WriteString(w, body)
			}))
			defer server.Close()
			client := integrationClient(t, integrationConfig(server))
			response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetTagWithResponse(context.Background(), "tag-1")
			if err != nil {
				t.Fatal(err)
			}
			wantCalls := int32(1)
			switch status {
			case 408, 429, 500, 502, 503, 504:
				wantCalls = 3
			}
			if calls.Load() != wantCalls {
				t.Errorf("requests = %d, want %d", calls.Load(), wantCalls)
			}
			if response.StatusCode() != status || string(response.Body) != body || response.HTTPResponse.Header.Get("X-Request-ID") != "synthetic-request-id" {
				t.Fatalf("final response was lost: %#v", response)
			}
		})
	}
}

func TestClientRetriesReadsUntilSuccess(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		t.Run(method, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				w.WriteHeader(http.StatusOK)
			}))
			defer server.Close()
			client := integrationClient(t, integrationConfig(server))
			request, _ := http.NewRequest(method, server.URL+"/v2/tags/tag-1", nil)
			response, err := client.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusOK || calls.Load() != 2 {
				t.Fatalf("status = %d, requests = %d", response.StatusCode, calls.Load())
			}
		})
	}
}

func TestClientGeneratedMutationIsNeverReplayed(t *testing.T) {
	var writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v2/tags" {
			t.Errorf("unexpected operation: %s %s", r.Method, r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["name"] != "created-once" || body["teamId"] != "team-1" {
			t.Errorf("unexpected generated mutation body: %v, %v", body, err)
		}
		writes.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"message":"failed after committing mutation"}`)
	}))
	defer server.Close()
	client := integrationClient(t, integrationConfig(server))
	response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateTagWithResponse(context.Background(), papi.SvrelayPublicv2PublicAPIServiceV2CreateTagJSONRequestBody{
		Name: "created-once", TeamId: "team-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode() != http.StatusInternalServerError || writes.Load() != 1 {
		t.Fatalf("mutation status = %d, writes = %d", response.StatusCode(), writes.Load())
	}
}

func TestClientDoesNotRetryOtherMethodsOrDisabledRetries(t *testing.T) {
	zero := 0
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions, http.MethodGet} {
		t.Run(method, func(t *testing.T) {
			var calls atomic.Int32
			config := Config{BaseURL: "https://example.com", BearerToken: "token", RetryWaitMin: time.Millisecond, RetryWaitMax: 2 * time.Millisecond}
			if method == http.MethodGet {
				config.MaxRetries = &zero
			}
			config.Transport = integrationRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				return integrationResponse(r, http.StatusServiceUnavailable, "final body"), nil
			})
			client := integrationClient(t, config)
			request, _ := http.NewRequest(method, "https://example.com/v2/tags/tag-1", strings.NewReader(`{}`))
			response, err := client.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if calls.Load() != 1 {
				t.Fatalf("requests = %d, want 1", calls.Load())
			}
		})
	}
}

func TestClientRetryAfterDoesNotRetryEarly(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		for _, test := range []struct {
			name, retryAfter string
			maximum          time.Duration
			deadline         time.Duration
		}{
			{"seconds_above_cap", "1", 20 * time.Millisecond, time.Second},
			{"overflowing_seconds", "18446744074", time.Second, 2 * time.Second},
			{"date_above_cap", time.Now().Add(time.Minute).UTC().Format(http.TimeFormat), 20 * time.Millisecond, time.Second},
			{"seconds_above_deadline", "1", 2 * time.Second, 100 * time.Millisecond},
		} {
			t.Run(fmt.Sprintf("%d/%s", status, test.name), func(t *testing.T) {
				var calls atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					w.Header().Set("Retry-After", test.retryAfter)
					w.WriteHeader(status)
					_, _ = io.WriteString(w, "retry-later")
				}))
				defer server.Close()
				config := integrationConfig(server)
				config.RetryWaitMax = test.maximum
				client := integrationClient(t, config)
				ctx, cancel := context.WithTimeout(context.Background(), test.deadline)
				defer cancel()
				request, _ := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/v2/tags/tag-1", nil)
				response, err := client.Do(request)
				if err != nil {
					t.Fatalf("expected final response without waiting: %v", err)
				}
				defer response.Body.Close()
				body, err := io.ReadAll(response.Body)
				if err != nil || string(body) != "retry-later" || response.StatusCode != status || calls.Load() != 1 {
					t.Fatalf("response = %d %q, requests = %d, read error = %v", response.StatusCode, body, calls.Load(), err)
				}
			})
		}
	}
}

func TestClientHonorsPermittedRetryAfter(t *testing.T) {
	var calls atomic.Int32
	times := make(chan time.Time, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		times <- time.Now()
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	}))
	defer server.Close()
	config := integrationConfig(server)
	config.RetryWaitMax = 2 * time.Second
	client := integrationClient(t, config)
	if _, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetTagWithResponse(context.Background(), "tag-1"); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Fatalf("requests = %d, want 2", calls.Load())
	}
	first, second := <-times, <-times
	if second.Sub(first) < time.Second {
		t.Fatalf("retry delay = %s, want at least one second", second.Sub(first))
	}
}

func TestClientTimeoutAndPreCanceledRequests(t *testing.T) {
	for _, preCanceled := range []bool{false, true} {
		t.Run(fmt.Sprint(preCanceled), func(t *testing.T) {
			var calls atomic.Int32
			client := integrationClient(t, Config{
				BaseURL: "https://example.com", BearerToken: "token", Timeout: 30 * time.Millisecond,
				Transport: integrationRoundTripFunc(func(r *http.Request) (*http.Response, error) {
					calls.Add(1)
					<-r.Context().Done()
					return nil, r.Context().Err()
				}),
			})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			wantError, wantCalls := context.DeadlineExceeded, int32(1)
			if preCanceled {
				cancel()
				wantError, wantCalls = context.Canceled, 0
			}
			_, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetTagWithResponse(ctx, "tag-1")
			if !errors.Is(err, wantError) || calls.Load() != wantCalls {
				t.Fatalf("error = %v, requests = %d; want %v, %d", err, calls.Load(), wantError, wantCalls)
			}
		})
	}
}

func TestClientNetworkRetriesAndSanitizedErrors(t *testing.T) {
	for _, succeed := range []bool{true, false} {
		t.Run(fmt.Sprint(succeed), func(t *testing.T) {
			var calls atomic.Int32
			config := Config{BaseURL: "https://example.com", BearerToken: "raw-bearer-secret", RetryWaitMin: time.Millisecond, RetryWaitMax: 2 * time.Millisecond}
			config.Transport = integrationRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				if calls.Add(1) == 3 && succeed {
					return integrationResponse(r, http.StatusOK, "readable body"), nil
				}
				return nil, errors.New("network failed: raw-bearer-secret raw-query-secret raw-body-secret")
			})
			client := integrationClient(t, config)
			request, _ := http.NewRequest(http.MethodGet, "https://example.com/v2/tags/tag-1?secret=raw-query-secret", nil)
			response, err := client.Do(request)
			if calls.Load() != 3 {
				t.Errorf("requests = %d, want 3", calls.Load())
			}
			if !succeed {
				if err == nil {
					t.Fatal("network failure returned no error")
				}
				integrationAssertSanitized(t, err)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			body, err := io.ReadAll(response.Body)
			if err != nil || string(body) != "readable body" {
				t.Fatalf("body = %q, error = %v", body, err)
			}
		})
	}
}

func TestClientCancellationStopsRetryWait(t *testing.T) {
	var calls atomic.Int32
	firstRequest := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(firstRequest)
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	config := integrationConfig(server)
	config.RetryWaitMin, config.RetryWaitMax = time.Second, 2*time.Second
	client := integrationClient(t, config)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetTagWithResponse(ctx, "tag-1")
		done <- err
	}()
	select {
	case <-firstRequest:
	case <-time.After(time.Second):
		t.Fatal("initial request did not arrive")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("cancellation did not interrupt retry delay")
	}
	if calls.Load() != 1 {
		t.Fatalf("requests after cancellation = %d", calls.Load())
	}
}

func TestClientDoesNotFollowRedirects(t *testing.T) {
	var destinationCalls atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		destinationCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer destination.Close()
	for _, crossOrigin := range []bool{false, true} {
		t.Run(fmt.Sprint(crossOrigin), func(t *testing.T) {
			var sourceCalls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				sourceCalls.Add(1)
				location := "/redirected"
				if crossOrigin {
					location = destination.URL + "/redirected"
				}
				w.Header().Set("Location", location)
				w.WriteHeader(http.StatusTemporaryRedirect)
				_, _ = io.WriteString(w, "redirect-body")
			}))
			defer server.Close()
			client := integrationClient(t, integrationConfig(server))
			response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetTagWithResponse(context.Background(), "tag-1")
			if err != nil {
				t.Fatal(err)
			}
			if response.StatusCode() != http.StatusTemporaryRedirect || string(response.Body) != "redirect-body" || sourceCalls.Load() != 1 || destinationCalls.Load() != 0 {
				t.Fatalf("redirect was followed or response lost: status %d, source calls %d, destination calls %d", response.StatusCode(), sourceCalls.Load(), destinationCalls.Load())
			}
		})
	}
}

func TestClientRejectsCrossOriginBeforeAuthentication(t *testing.T) {
	var calls atomic.Int32
	client := integrationClient(t, Config{
		BaseURL: "https://configured.example", ClientID: "synthetic-client", ClientSecret: "synthetic-secret",
		Transport: integrationRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			return integrationResponse(r, http.StatusOK, `{}`), nil
		}),
	})
	for _, target := range []string{"https://other.example/v2/tags/tag-1?secret=raw-query-secret", "http://configured.example/v2/tags/tag-1", "https://configured.example:444/v2/tags/tag-1"} {
		request, _ := http.NewRequest(http.MethodGet, target, nil)
		if _, err := client.Do(request); err == nil {
			t.Errorf("cross-origin request accepted: %s", target)
		} else {
			integrationAssertSanitized(t, err)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("cross-origin rejection made %d network calls, including authentication", calls.Load())
	}
}

func TestClientClosesRequestBodyOnPreflightFailure(t *testing.T) {
	for _, crossOrigin := range []bool{false, true} {
		t.Run(fmt.Sprint(crossOrigin), func(t *testing.T) {
			var calls atomic.Int32
			client := integrationClient(t, Config{
				BaseURL: "https://configured.example", ClientID: "synthetic-client", ClientSecret: "synthetic-secret",
				Transport: integrationRoundTripFunc(func(r *http.Request) (*http.Response, error) {
					calls.Add(1)
					if r.URL.Path != "/v2/auth/token" {
						t.Error("resource request reached transport despite authentication failure")
					}
					return integrationResponse(r, http.StatusUnauthorized, `{}`), nil
				}),
			})
			target, wantCalls := "https://configured.example/v2/tags", int32(1)
			if crossOrigin {
				target, wantCalls = "https://other.example/v2/tags", 0
			}
			body := &integrationTrackedBody{Reader: strings.NewReader(`{"name":"unsubmitted"}`)}
			request, _ := http.NewRequest(http.MethodPost, target, body)
			if _, err := client.Do(request); err == nil {
				t.Fatal("preflight failure returned no error")
			}
			if body.closed.Load() == 0 || calls.Load() != wantCalls {
				t.Fatalf("body closes = %d, requests = %d; want body closed and %d requests", body.closed.Load(), calls.Load(), wantCalls)
			}
		})
	}
}

func TestClientAuthenticationFailuresAreNeverRetried(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var tokenCalls, papiCalls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v2/auth/token" {
					tokenCalls.Add(1)
				} else {
					papiCalls.Add(1)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{}`)
			}))
			defer server.Close()
			config := integrationConfig(server)
			config.BearerToken = ""
			config.ClientID, config.ClientSecret = "synthetic-client", "synthetic-secret"
			client := integrationClient(t, config)
			_, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetTagWithResponse(context.Background(), "tag-1")
			if err == nil || tokenCalls.Load() != 1 || papiCalls.Load() != 0 {
				t.Fatalf("error = %v, token exchanges = %d, PAPI calls = %d", err, tokenCalls.Load(), papiCalls.Load())
			}
		})
	}
}

func TestClientPermanentTransportFailuresAreNeverRetried(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
	}{
		{"tls_unknown_authority", x509.UnknownAuthorityError{Cert: &x509.Certificate{}}},
		{"tls_verification", &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{Cert: &x509.Certificate{}}}},
		{"dns_not_found", &net.DNSError{Name: "synthetic.invalid", Err: "not found", IsNotFound: true}},
		{"invalid_header", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls, serverCalls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				serverCalls.Add(1)
				w.WriteHeader(http.StatusOK)
			}))
			defer server.Close()
			config := integrationConfig(server)
			config.Transport = integrationRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				if test.err != nil {
					return nil, test.err
				}
				return server.Client().Transport.RoundTrip(r)
			})
			client := integrationClient(t, config)
			_, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetTagWithResponse(context.Background(), "tag-1", func(_ context.Context, r *http.Request) error {
				if test.name == "invalid_header" {
					r.Header.Set("X-Test", "invalid\nheader")
				}
				return nil
			})
			if err == nil || calls.Load() != 1 || serverCalls.Load() != 0 {
				t.Fatalf("error = %v, transport attempts = %d, server calls = %d", err, calls.Load(), serverCalls.Load())
			}
		})
	}
}

type integrationRoundTripFunc func(*http.Request) (*http.Response, error)

type integrationTrackedBody struct {
	io.Reader
	closed atomic.Int32
}

func (b *integrationTrackedBody) Close() error {
	b.closed.Add(1)
	return nil
}

func (f integrationRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func integrationResponse(request *http.Request, status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status, Status: fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header: http.Header{"Content-Type": []string{"application/json"}},
		Body:   io.NopCloser(strings.NewReader(body)), Request: request,
	}
}

func integrationClient(t *testing.T, config Config) *Client {
	t.Helper()
	client, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func integrationConfig(server *httptest.Server) Config {
	return Config{
		BaseURL: server.URL, BearerToken: "synthetic-token", Transport: server.Client().Transport,
		Timeout: 5 * time.Second, RetryWaitMin: time.Millisecond, RetryWaitMax: 5 * time.Millisecond,
	}
}

func integrationAssertSanitized(t *testing.T, err error) {
	t.Helper()
	for _, secret := range []string{"raw-bearer-secret", "raw-query-secret", "raw-body-secret"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error exposed sensitive data: %v", err)
		}
	}
}
