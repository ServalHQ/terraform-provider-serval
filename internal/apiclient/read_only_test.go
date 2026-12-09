package apiclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
)

func TestExplicitReadOnlyGeneratedSearchRetries(t *testing.T) {
	for _, status := range []int{200, 400, 401, 403, 404, 408, 429, 500, 501, 502, 503, 504} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var calls atomic.Int32
			var firstBody string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				count := calls.Add(1)
				body, _ := io.ReadAll(r.Body)
				if count == 1 {
					firstBody = string(body)
				}
				if r.Method != http.MethodPost || r.URL.Path != "/v2/app-resources/search" || r.Header.Get("Authorization") != "Bearer synthetic-token" || string(body) != firstBody || !strings.Contains(string(body), `"externalIds":["external"]`) {
					t.Errorf("search request body/authentication changed across retries")
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(status)
				_, _ = io.WriteString(w, `{"data":[]}`)
			}))
			defer server.Close()
			config := integrationConfig(server)
			config.BearerToken = "synthetic-token"
			client := integrationClient(t, config)
			appIDs, externalIDs := []string{"app"}, []string{"external"}
			result, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2SearchAppResourcesWithResponse(WithReadOnly(context.Background()), papi.SvrelayPublicv2PublicAPIServiceV2SearchAppResourcesJSONRequestBody{AppInstanceIds: &appIDs, ExternalIds: &externalIDs})
			if err != nil {
				t.Fatal(err)
			}
			want := int32(1)
			switch status {
			case 408, 429, 500, 502, 503, 504:
				want = 3
			}
			if calls.Load() != want || result.StatusCode() != status || string(result.Body) != `{"data":[]}` {
				t.Fatalf("calls=%d want=%d status=%d", calls.Load(), want, result.StatusCode())
			}
		})
	}
}

func TestReadOnlyMarkerDoesNotMakeOtherMethodsReplayable(t *testing.T) {
	for _, method := range []string{http.MethodPut, http.MethodPatch, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			calls := 0
			config := Config{BaseURL: "https://example.test", BearerToken: "synthetic-token", Transport: integrationRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				return integrationResponse(r, 503, ""), nil
			})}
			client := integrationClient(t, config)
			request, _ := http.NewRequestWithContext(WithReadOnly(context.Background()), method, "https://example.test/v2/tags/id", strings.NewReader(`{}`))
			result, err := client.Do(request)
			if err != nil {
				t.Fatal(err)
			}
			result.Body.Close()
			if calls != 1 {
				t.Fatalf("mutation method replayed %d times", calls)
			}
		})
	}
}

func TestReadOnlySearchRespectsCallerDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		config := Config{BaseURL: "https://example.test", BearerToken: "synthetic-token", RetryWaitMin: time.Second, RetryWaitMax: time.Second,
			Transport: integrationRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				return integrationResponse(r, 503, ""), nil
			})}
		client := integrationClient(t, config)
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		_, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2SearchAppResources(WithReadOnly(ctx), papi.SvrelayPublicv2PublicAPIServiceV2SearchAppResourcesJSONRequestBody{})
		if !errors.Is(err, context.DeadlineExceeded) || calls != 1 {
			t.Fatalf("read-only retry escaped deadline: calls=%d err=%v", calls, err)
		}
	})
}
