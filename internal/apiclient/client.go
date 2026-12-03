package apiclient

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/auth"
	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
	"golang.org/x/net/http/httpguts"
)

type Config struct {
	BaseURL      string
	ClientID     string
	ClientSecret string
	BearerToken  string
	UserAgent    string
	Transport    http.RoundTripper
	Timeout      time.Duration
	MaxRetries   *int
	RetryWaitMin time.Duration
	RetryWaitMax time.Duration
}

type Client struct {
	PAPI *papi.ClientWithResponses
	http *http.Client
}

func New(config Config) (*Client, error) {
	if config.BaseURL == "" {
		config.BaseURL = "https://public.api.serval.com/"
	}
	base, err := url.Parse(config.BaseURL)
	if err != nil || (base.Scheme != "https" && base.Scheme != "http") || base.Hostname() == "" ||
		base.User != nil || base.RawQuery != "" || base.ForceQuery || base.Fragment != "" {
		return nil, errors.New("API base URL must be an absolute HTTP(S) URL without credentials, query or fragment")
	}
	if config.BearerToken == "" && (config.ClientID == "" || config.ClientSecret == "") {
		return nil, errors.New("API authentication requires a bearer token or both client ID and client secret")
	}
	if !httpguts.ValidHeaderFieldValue(config.BearerToken) || !httpguts.ValidHeaderFieldValue(config.UserAgent) {
		return nil, errors.New("API authentication or User-Agent contains invalid header characters")
	}
	if config.Timeout < 0 || config.RetryWaitMin < 0 || config.RetryWaitMax < 0 || (config.MaxRetries != nil && *config.MaxRetries < 0) {
		return nil, errors.New("API timeout and retry settings must not be negative")
	}
	if config.Timeout == 0 {
		config.Timeout = time.Minute
	}
	if config.RetryWaitMin == 0 {
		config.RetryWaitMin = 500 * time.Millisecond
	}
	if config.RetryWaitMax == 0 {
		config.RetryWaitMax = 10 * time.Second
	}
	if config.RetryWaitMin > config.RetryWaitMax {
		return nil, errors.New("API minimum retry wait must not exceed maximum retry wait")
	}
	if config.UserAgent == "" {
		config.UserAgent = "terraform-provider-serval"
	}
	if config.Transport == nil {
		config.Transport = http.DefaultTransport
	}

	guard := &originTransport{base: base, next: config.Transport, userAgent: config.UserAgent}
	authClient, err := auth.NewClientWithResponses(config.BaseURL, auth.WithHTTPClient(&http.Client{
		Transport: guard, Timeout: config.Timeout, CheckRedirect: noRedirect,
	}))
	if err != nil {
		return nil, requestFailure(err)
	}
	transport := &authenticatedTransport{next: guard, bearer: config.BearerToken}
	if config.BearerToken == "" {
		transport.tokens = newTokenSource(authClient, config.ClientID, config.ClientSecret)
	}
	client := &Client{http: &http.Client{
		Transport: newRetryTransport(transport, config), Timeout: config.Timeout, CheckRedirect: noRedirect,
	}}
	client.PAPI, err = papi.NewClientWithResponses(config.BaseURL, papi.WithHTTPClient(client))
	if err != nil {
		return nil, requestFailure(err)
	}
	return client, nil
}

func (c *Client) Do(request *http.Request) (*http.Response, error) {
	response, err := c.http.Do(request)
	if err != nil {
		return response, requestFailure(err)
	}
	return response, nil
}

func noRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

type originTransport struct {
	base      *url.URL
	next      http.RoundTripper
	userAgent string
}

func (t *originTransport) check(request *http.Request) error {
	if request.URL.User != nil || !strings.EqualFold(request.URL.Scheme, t.base.Scheme) || !strings.EqualFold(request.URL.Host, t.base.Host) {
		return authFailure("request is outside the configured API origin", 0, nil)
	}
	return request.Context().Err()
}

func (t *originTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if err := t.check(request); err != nil {
		closeRequestBody(request)
		return nil, err
	}
	request = request.Clone(request.Context())
	request.Header.Set("User-Agent", t.userAgent)
	return t.next.RoundTrip(request)
}

type authenticatedTransport struct {
	next   *originTransport
	bearer string
	tokens *tokenSource
}

func (t *authenticatedTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if err := t.next.check(request); err != nil {
		closeRequestBody(request)
		return nil, err
	}
	token := t.bearer
	if t.tokens != nil {
		var err error
		token, err = t.tokens.token(request.Context())
		if err != nil {
			closeRequestBody(request)
			return nil, err
		}
	}
	request = request.Clone(request.Context())
	request.Header.Set("Authorization", "Bearer "+token)
	return t.next.RoundTrip(request)
}

func closeRequestBody(request *http.Request) {
	if request.Body != nil {
		_ = request.Body.Close()
	}
}
