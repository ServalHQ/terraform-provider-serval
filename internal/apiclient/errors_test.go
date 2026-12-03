package apiclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestCheckResponsePreservesResponse(t *testing.T) {
	for _, status := range []int{199, 200, 204, 299, 300, 400, 401, 404, 429, 500} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			body := &observedErrorBody{Reader: strings.NewReader("private response body")}
			response := &http.Response{
				StatusCode: status,
				Header:     http.Header{"X-Request-Id": {"request-1"}},
				Body:       body,
			}
			err := CheckResponse(response)
			if status >= 200 && status < 300 {
				if err != nil {
					t.Fatalf("CheckResponse() = %v, want nil", err)
				}
			} else {
				var apiErr *APIError
				if !errors.As(err, &apiErr) || apiErr.StatusCode != status {
					t.Fatalf("CheckResponse() = %v, want APIError with status %d", err, status)
				}
				if strings.Contains(err.Error(), "private") {
					t.Fatal("error exposes response body")
				}
			}
			if response.Body != body || body.reads != 0 || body.closed {
				t.Fatal("CheckResponse changed, read, or closed the response body")
			}
			if response.StatusCode != status || response.Header.Get("X-Request-Id") != "request-1" {
				t.Fatal("CheckResponse changed response metadata")
			}
			contents, err := io.ReadAll(response.Body)
			if err != nil || string(contents) != "private response body" {
				t.Fatalf("response body is no longer readable: %q, %v", contents, err)
			}
		})
	}
}

func TestCheckResponseMissing(t *testing.T) {
	var apiErr *APIError
	if err := CheckResponse(nil); !errors.As(err, &apiErr) || apiErr.StatusCode != 0 {
		t.Fatalf("CheckResponse(nil) = %v, want APIError with status 0", err)
	}
}

func TestAuthErrorSafeFormatting(t *testing.T) {
	cause := &url.Error{
		Op:  "Post",
		URL: "https://client-id:client-secret@example.com/token?secret=query-secret",
		Err: errors.New("response body includes bearer-secret"),
	}
	err := authFailure("token exchange failed", http.StatusUnauthorized, cause)
	var authErr *AuthError
	if !errors.As(err, &authErr) || authErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("authFailure() = %v, want AuthError with status 401", err)
	}
	if !errors.Is(err, cause) || errors.Unwrap(err) != cause {
		t.Fatal("AuthError lost its cause")
	}
	var urlErr *url.Error
	if !errors.As(err, &urlErr) || urlErr != cause {
		t.Fatal("AuthError lost the underlying error type")
	}
	for _, value := range []any{err, *authErr} {
		for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q"} {
			message := fmt.Sprintf(format, value)
			if !strings.Contains(message, "token exchange failed") || !strings.Contains(message, "401") {
				t.Fatalf("format %s omitted safe diagnostic context: %q", format, message)
			}
			assertErrorHasNoSecrets(t, message)
		}
	}
}

func TestRequestFailureSafeFormatting(t *testing.T) {
	cause := &url.Error{
		Op:  "Get",
		URL: "https://client-id:client-secret@example.com/private?secret=query-secret",
		Err: errors.New("bearer-secret"),
	}
	err := requestFailure(cause)
	if !errors.Is(err, cause) || errors.Unwrap(err) != cause {
		t.Fatal("requestFailure lost its cause")
	}
	var urlErr *url.Error
	if !errors.As(err, &urlErr) || urlErr != cause {
		t.Fatal("requestFailure lost the underlying error type")
	}
	for _, value := range []any{err, *err.(*requestError)} {
		for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q"} {
			message := fmt.Sprintf(format, value)
			if !strings.Contains(message, "HTTP request failed") {
				t.Fatalf("format %s omitted safe diagnostic context: %q", format, message)
			}
			assertErrorHasNoSecrets(t, message)
		}
	}
}

func TestRequestFailurePreservesAuthenticationAndCancellation(t *testing.T) {
	for _, canceled := range []error{context.Canceled, context.DeadlineExceeded} {
		t.Run(canceled.Error(), func(t *testing.T) {
			authErr := authFailure("token request canceled", 0, canceled)
			wrapped := fmt.Errorf("client-secret query-secret: %w", authErr)
			err := requestFailure(wrapped)
			var got *AuthError
			if !errors.As(err, &got) || got != authErr {
				t.Fatal("requestFailure lost AuthError")
			}
			if !errors.Is(err, canceled) || !errors.Is(err, wrapped) {
				t.Fatal("requestFailure lost its error chain")
			}
			for _, format := range []string{"%v", "%+v", "%#v"} {
				message := fmt.Sprintf(format, err)
				if !strings.Contains(message, "token request canceled") {
					t.Fatalf("format %s omitted authentication error: %q", format, message)
				}
				assertErrorHasNoSecrets(t, message)
			}
			if !errors.Is(requestFailure(canceled), canceled) {
				t.Fatal("requestFailure lost direct cancellation")
			}
		})
	}
}

func TestRequestFailureNil(t *testing.T) {
	if err := requestFailure(nil); err != nil {
		t.Fatalf("requestFailure(nil) = %v, want nil", err)
	}
}

func assertErrorHasNoSecrets(t *testing.T, message string) {
	t.Helper()
	for _, secret := range []string{"client-id", "client-secret", "query-secret", "bearer-secret", "example.com", "response body"} {
		if strings.Contains(message, secret) {
			t.Fatalf("formatted error exposes %q: %q", secret, message)
		}
	}
}

type observedErrorBody struct {
	*strings.Reader
	reads  int
	closed bool
}

func (body *observedErrorBody) Read(p []byte) (int, error) {
	body.reads++
	return body.Reader.Read(p)
}

func (body *observedErrorBody) Close() error {
	body.closed = true
	return nil
}
