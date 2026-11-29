package guidance

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/ServalHQ/serval-go"
	"github.com/ServalHQ/serval-go/option"
)

func TestUseSkillsEndpoint(t *testing.T) {
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/skills" && r.URL.Query().Get("pageToken") == "":
			_, _ = w.Write([]byte(`{"data":[{"id":"s1"}],"nextPageToken":"p2"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v2/skills":
			_, _ = w.Write([]byte(`{"data":[{"id":"s2"}],"nextPageToken":""}`))
		case r.Method == http.MethodDelete:
			_, _ = w.Write([]byte(`{}`))
		default:
			_, _ = w.Write([]byte(`{"data":{"id":"s1"}}`))
		}
	}))
	defer srv.Close()

	client := serval.NewClient(
		option.WithBaseURL(srv.URL),
		option.WithBearerToken("test"),
		option.WithMaxRetries(0),
	)
	UseSkillsEndpoint(&client)

	ctx := context.Background()
	if _, err := client.Guidances.New(ctx, serval.GuidanceNewParams{}); err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := client.Guidances.Get(ctx, "s1"); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if _, err := client.Guidances.Update(ctx, "s1", serval.GuidanceUpdateParams{}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if _, err := client.Guidances.Delete(ctx, "s1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	page, err := client.Guidances.List(ctx, serval.GuidanceListParams{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if _, err := page.GetNextPage(); err != nil {
		t.Fatalf("GetNextPage: %v", err)
	}

	want := []string{
		"POST /v2/skills",
		"GET /v2/skills/s1",
		"PUT /v2/skills/s1",
		"DELETE /v2/skills/s1",
		"GET /v2/skills",
		"GET /v2/skills",
	}
	if len(got) != len(want) {
		t.Fatalf("requests = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("request %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestRewriteToSkills(t *testing.T) {
	cases := map[string]string{
		"/v2/guidances":            "/v2/skills",
		"/v2/guidances/abc":        "/v2/skills/abc",
		"/prefix/v2/guidances/abc": "/prefix/v2/skills/abc",
		"/v2/guidances-other":      "/v2/guidances-other",
		"/v2/workflows":            "/v2/workflows",
	}
	for in, want := range cases {
		if got := rewriteToSkills(in); got != want {
			t.Errorf("rewriteToSkills(%q) = %q, want %q", in, got, want)
		}
	}
}
