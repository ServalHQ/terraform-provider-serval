package apiclient

import (
	"context"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/auth"
	"golang.org/x/net/http/httpguts"
)

type tokenSource struct {
	client                 *auth.ClientWithResponses
	clientID, clientSecret string
	now                    func() time.Time
	mu                     sync.Mutex
	accessToken            string
	expiresAt              time.Time
	inflight               *tokenRefresh
}

type tokenRefresh struct {
	done     chan struct{}
	token    string
	err      error
	canceled bool
}

func newTokenSource(client *auth.ClientWithResponses, clientID, clientSecret string) *tokenSource {
	return &tokenSource{client: client, clientID: clientID, clientSecret: clientSecret, now: time.Now}
}

func (s *tokenSource) token(ctx context.Context) (string, error) {
	for {
		if err := ctx.Err(); err != nil {
			return "", authFailure("token request canceled", 0, err)
		}
		s.mu.Lock()
		if s.accessToken != "" && s.now().Before(s.expiresAt.Add(-10*time.Second)) {
			token := s.accessToken
			s.mu.Unlock()
			return token, nil
		}
		refresh := s.inflight
		if refresh == nil {
			refresh = &tokenRefresh{done: make(chan struct{})}
			s.inflight = refresh
			s.mu.Unlock()

			token, expiresAt, err := s.fetch(ctx)
			canceled := ctx.Err() != nil
			if canceled {
				token, err = "", authFailure("token request canceled", 0, ctx.Err())
			}
			s.mu.Lock()
			if err == nil {
				s.accessToken, s.expiresAt = token, expiresAt
			}
			refresh.token, refresh.err, refresh.canceled = token, err, canceled
			s.inflight = nil
			close(refresh.done)
			s.mu.Unlock()
			return token, err
		}
		s.mu.Unlock()

		select {
		case <-ctx.Done():
			return "", authFailure("token request canceled", 0, ctx.Err())
		case <-refresh.done:
			if err := ctx.Err(); err != nil {
				return "", authFailure("token request canceled", 0, err)
			}
			// The fetching caller's cancellation must not fail other live callers.
			if refresh.canceled {
				continue
			}
			return refresh.token, refresh.err
		}
	}
}

func (s *tokenSource) fetch(ctx context.Context) (string, time.Time, error) {
	grantType := auth.ClientCredentials
	started := s.now()
	response, err := s.client.SvauthPublicPublicAPIServiceCreateTokenWithFormdataBodyWithResponse(
		ctx,
		auth.SvauthPublicPublicAPIServiceCreateTokenFormdataRequestBody{GrantType: &grantType},
		func(_ context.Context, request *http.Request) error {
			request.SetBasicAuth(s.clientID, s.clientSecret)
			return nil
		},
	)
	if err != nil {
		return "", time.Time{}, authFailure("token exchange failed", 0, err)
	}
	if response.StatusCode() != http.StatusOK {
		return "", time.Time{}, authFailure("token endpoint returned an error", response.StatusCode(), nil)
	}
	token := response.JSON200
	if token == nil || token.AccessToken == nil || strings.TrimSpace(*token.AccessToken) == "" {
		return "", time.Time{}, authFailure("token response missing access token", response.StatusCode(), nil)
	}
	if !httpguts.ValidHeaderFieldValue(*token.AccessToken) {
		return "", time.Time{}, authFailure("access token contains invalid header characters", response.StatusCode(), nil)
	}
	if token.TokenType != nil && !strings.EqualFold(*token.TokenType, "Bearer") {
		return "", time.Time{}, authFailure("token response has unsupported token type", response.StatusCode(), nil)
	}
	if token.ExpiresIn == nil || *token.ExpiresIn <= 0 || int64(*token.ExpiresIn) > math.MaxInt64/int64(time.Second) {
		return "", time.Time{}, authFailure("token response has invalid expiry", response.StatusCode(), nil)
	}
	expiresAt := started.Add(time.Duration(*token.ExpiresIn) * time.Second)
	if !s.now().Before(expiresAt) {
		return "", time.Time{}, authFailure("token response already expired", response.StatusCode(), nil)
	}
	return *token.AccessToken, expiresAt, nil
}
