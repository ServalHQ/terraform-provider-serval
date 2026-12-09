package apiclient

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/hashicorp/go-retryablehttp"
)

type retryTransport struct {
	once  http.RoundTripper
	reads http.RoundTripper
}

type readOnlyKey struct{}

// WithReadOnly marks an explicitly declared read-only POST for the same bounded
// transient retries as GET. Mutation calls must never receive this context.
func WithReadOnly(ctx context.Context) context.Context {
	return context.WithValue(ctx, readOnlyKey{}, true)
}

func newRetryTransport(transport http.RoundTripper, config Config) http.RoundTripper {
	client := retryablehttp.NewClient()
	client.HTTPClient = &http.Client{Transport: transport, CheckRedirect: noRedirect}
	client.Logger = nil
	client.RetryMax = 2
	if config.MaxRetries != nil {
		client.RetryMax = *config.MaxRetries
	}
	client.RetryWaitMin = config.RetryWaitMin
	client.RetryWaitMax = config.RetryWaitMax
	client.ErrorHandler = retryablehttp.PassthroughErrorHandler
	client.CheckRetry = func(ctx context.Context, response *http.Response, err error) (bool, error) {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if err != nil {
			var authError *AuthError
			var dnsError *net.DNSError
			var unknownAuthority x509.UnknownAuthorityError
			if errors.As(err, &authError) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
				errors.As(err, &unknownAuthority) ||
				(errors.As(err, &dnsError) && dnsError.IsNotFound) {
				return false, nil
			}
			return retryablehttp.DefaultRetryPolicy(ctx, response, err)
		}
		switch response.StatusCode {
		case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusInternalServerError,
			http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			if response.StatusCode == http.StatusTooManyRequests || response.StatusCode == http.StatusServiceUnavailable {
				seconds, parseErr := strconv.ParseInt(response.Header.Get("Retry-After"), 10, 64)
				// Bound seconds before the library converts them to a duration, which can overflow.
				if errors.Is(parseErr, strconv.ErrRange) || (parseErr == nil && seconds > int64(config.RetryWaitMax/time.Second)) {
					return false, nil
				}
			}
			// The library handles Retry-After on 429/503. Never shorten the server's delay to fit our budget.
			delay := retryablehttp.DefaultBackoff(0, 0, 0, response)
			if delay < 0 || delay > config.RetryWaitMax {
				return false, nil
			}
			if deadline, ok := ctx.Deadline(); ok && delay >= time.Until(deadline) {
				return false, nil
			}
			return true, nil
		default:
			return false, nil
		}
	}
	return &retryTransport{once: transport, reads: &retryablehttp.RoundTripper{Client: client}}
}

func (t *retryTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	readOnly, _ := request.Context().Value(readOnlyKey{}).(bool)
	if request.Method == http.MethodGet || request.Method == http.MethodHead || (request.Method == http.MethodPost && readOnly) {
		return t.reads.RoundTrip(request)
	}
	// Mutations must not be buffered or replayed: a failed response may follow a committed write.
	return t.once.RoundTrip(request)
}
