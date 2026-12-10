package acceptance_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

var listSourceKinds = []string{"access_policy", "app_instance", "app_resource", "app_resource_role", "custom_service", "group", "user", "workflow", "workspace", "skill", "form", "access_profile", "access_profile_grant", "approval_procedure"}

func TestTerraformListDataSources(t *testing.T) {
	terraformExecutable(t)
	fixture := newListFixture(t)
	checks := []resource.TestCheckFunc{}
	for _, kind := range listSourceKinds {
		count := "2"
		if kind == "user" {
			count = "1001"
		}
		checks = append(checks, resource.TestCheckResourceAttr(listAddress(kind), "items.#", count),
			resource.TestCheckResourceAttr(listAddress(kind), "items.0.id", kind+"-0000"))
	}
	checks = append(checks,
		resource.TestCheckResourceAttr(listAddress("app_instance"), "workspace_id", "workspace-filter"),
		resource.TestCheckResourceAttr(listAddress("app_instance"), "items.0.workspace_id", "00000000-0000-4000-8000-000000000010"),
		resource.TestCheckResourceAttr(listAddress("app_resource"), "items.0.external_id", "external-group-42"),
		resource.TestCheckResourceAttr(listAddress("app_resource_role"), "items.0.is_ingested", "true"),
		resource.TestCheckResourceAttr(listAddress("app_resource_role"), "items.0.provisioning_method.linked_roles.linked_role_ids.#", "2"),
		resource.TestCheckResourceAttr(listAddress("group"), "items.0.externally_managed", "true"),
		resource.TestCheckResourceAttr(listAddress("user"), "include_deactivated", "false"),
		resource.TestCheckResourceAttr(listAddress("user"), "items.1000.id", "user-1000"),
		resource.TestCheckNoResourceAttr(listAddress("workflow"), "items.0.approval_procedure_id"),
		resource.TestCheckResourceAttr(listAddress("skill"), "skill_type", "SKILL_TYPE_CATALYST"),
		resource.TestCheckResourceAttr(listAddress("skill"), "items.0.skill_type", "SKILL_TYPE_CATALYST"),
		resource.TestCheckNoResourceAttr(listAddress("skill"), "items.0.content"),
		resource.TestCheckNoResourceAttr(listAddress("form"), "items.0.content"),
		resource.TestCheckResourceAttr(listAddress("form"), "is_published", "false"),
		resource.TestCheckResourceAttr(listAddress("access_profile"), "items.0.matching_criteria.current_workspace.workspace_roles.0", "TEAM_ROLE_VIEWER"),
		resource.TestCheckResourceAttr(listAddress("access_profile"), "items.0.birthright.matching_criteria.current_workspace.workspace_roles.0", "TEAM_ROLE_BUILDER"),
		resource.TestCheckNoResourceAttr(listAddress("access_profile"), "items.0.grants"),
		resource.TestCheckResourceAttr(listAddress("access_profile_grant"), "items.0.tracks_workspace_default_access_profile", "false"),
		resource.TestCheckResourceAttr(listAddress("approval_procedure"), "items.0.timeout_seconds", "3600"),
	)
	config := fixture.config(listSourceKinds...)
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{Config: config, Check: resource.ComposeTestCheckFunc(checks...), ConfigPlanChecks: emptyPlans()},
			{PreConfig: fixture.reversePages, Config: config, PlanOnly: true, ConfigPlanChecks: emptyPlans()},
		},
	})
	fixture.assertRequests(t, listSourceKinds...)
}

func TestTerraformListEmptyAndIntermediatePages(t *testing.T) {
	terraformExecutable(t)
	for _, mode := range []string{"empty", "null", "omitted", "empty_first_page"} {
		t.Run(mode, func(t *testing.T) {
			fixture := newListFixture(t)
			fixture.mode = mode
			count := "0"
			if mode == "empty_first_page" {
				count = "1"
			}
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, ProtoV6ProviderFactories: factories(),
				Steps: []resource.TestStep{{Config: fixture.config("workspace"), Check: resource.TestCheckResourceAttr(listAddress("workspace"), "items.#", count), ConfigPlanChecks: emptyPlans()}},
			})
			fixture.assertRequests(t, "workspace")
		})
	}
}

func TestTerraformListFailuresAndRecovery(t *testing.T) {
	terraformExecutable(t)
	for _, test := range []struct{ mode, errorPattern string }{
		{"later_page_forbidden", `403`},
		{"repeated_cursor", `(?i)(cursor|pagination|token)`},
		{"duplicate_identity", `(?i)(duplicate|identity)`},
		{"malformed_items", `(?i)(array|items|data)`},
	} {
		t.Run(test.mode, func(t *testing.T) {
			fixture := newListFixture(t)
			config := fixture.config("workspace")
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, ProtoV6ProviderFactories: factories(),
				Steps: []resource.TestStep{
					{Config: config, Check: resource.TestCheckResourceAttr(listAddress("workspace"), "items.#", "2")},
					{PreConfig: func() { fixture.setMode(test.mode) }, Config: config, PlanOnly: true, ExpectError: regexp.MustCompile(test.errorPattern)},
					{PreConfig: func() { fixture.setMode("") }, Config: config, Check: resource.TestCheckResourceAttr(listAddress("workspace"), "items.#", "2"), ConfigPlanChecks: emptyPlans()},
				},
			})
			fixture.assertRequests(t, "workspace")
		})
	}
}

func TestTerraformListScopeValidation(t *testing.T) {
	terraformExecutable(t)
	for _, kind := range []string{"app_instance", "app_resource", "app_resource_role", "access_policy", "custom_service", "workflow", "skill", "form", "access_profile", "access_profile_grant", "approval_procedure"} {
		t.Run(kind, func(t *testing.T) {
			fixture := newListFixture(t)
			config := providerConfig(fixture.server.URL, false) + fmt.Sprintf("\ndata %q \"test\" {}\n", "serval_"+listName(kind))
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, ProtoV6ProviderFactories: factories(),
				Steps: []resource.TestStep{{Config: config, ExpectError: regexp.MustCompile(`(?i)(at least one|at-least-one|missing.*configuration|missing required argument)`)}},
			})
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			if len(fixture.requests) != 0 {
				t.Fatalf("invalid scope reached the API: %v", fixture.requests)
			}
		})
	}
}

func listName(kind string) string {
	if kind == "access_policy" {
		return "access_policies"
	}
	return kind + "s"
}

func listAddress(kind string) string { return "data.serval_" + listName(kind) + ".test" }

type listFixture struct {
	mu         sync.Mutex
	server     *httptest.Server
	objects    map[string]map[string]any
	requests   map[string]map[string]int
	mode       string
	reverse    bool
	unexpected []string
}

func newListFixture(t *testing.T) *listFixture {
	t.Helper()
	raw, err := os.ReadFile("testdata/datasources.json")
	if err != nil {
		t.Fatal(err)
	}
	var envelopes map[string]struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelopes); err != nil {
		t.Fatal(err)
	}
	fixture := &listFixture{objects: map[string]map[string]any{}, requests: map[string]map[string]int{}}
	for _, kind := range listSourceKinds {
		fixture.objects[kind] = envelopes[kind].Data
	}
	for _, name := range []string{"approvalProcedureId", "package", "folderId"} {
		delete(fixture.objects["workflow"], name)
	}
	fixture.objects["skill"]["skillType"] = "SKILL_TYPE_CATALYST"
	fixture.objects["access_profile"]["matchingCriteria"].(map[string]any)["currentTeam"] = map[string]any{"teamRoles": []any{"TEAM_ROLE_VIEWER"}}
	fixture.objects["access_profile"]["birthright"].(map[string]any)["matchingCriteria"] = map[string]any{"currentTeam": map[string]any{"teamRoles": []any{"TEAM_ROLE_BUILDER"}}}
	fixture.server = httptest.NewServer(http.HandlerFunc(fixture.serveHTTP))
	t.Cleanup(fixture.server.Close)
	return fixture
}

func listFilters(kind string) (string, url.Values) {
	switch kind {
	case "workspace":
		return "", url.Values{}
	case "user":
		return `include_deactivated = false
  emails = ["owner@example.test", "other@example.test"]`, url.Values{"includeDeactivated": {"false"}, "emails": {"owner@example.test", "other@example.test"}}
	case "group":
		return `workspace_id = "workspace-filter"
  user_id = "user-filter"
  omit_members = false`, url.Values{"teamId": {"workspace-filter"}, "userId": {"user-filter"}, "omitMembers": {"false"}}
	case "app_resource":
		return `app_instance_id = "app-filter"`, url.Values{"appInstanceId": {"app-filter"}}
	case "app_resource_role":
		return `resource_id = "resource-filter"`, url.Values{"resourceId": {"resource-filter"}}
	case "skill":
		return `workspace_id = "workspace-filter"
  skill_type = "SKILL_TYPE_CATALYST"`, url.Values{"teamId": {"workspace-filter"}, "skillType": {"SKILL_TYPE_CATALYST"}}
	case "form":
		return `workspace_id = "workspace-filter"
  is_published = false`, url.Values{"teamId": {"workspace-filter"}, "isPublished": {"false"}}
	case "access_profile":
		return `workspace_id = "workspace-filter"
  workflow_id = "workflow-filter"`, url.Values{"teamId": {"workspace-filter"}, "workflowId": {"workflow-filter"}}
	case "access_profile_grant":
		return `workspace_id = "workspace-filter"
  access_profile_id = "profile-filter"
  skill_id = "skill-filter"`, url.Values{"teamId": {"workspace-filter"}, "accessProfileId": {"profile-filter"}, "skillId": {"skill-filter"}}
	default:
		return `workspace_id = "workspace-filter"`, url.Values{"teamId": {"workspace-filter"}}
	}
}

func (f *listFixture) config(kinds ...string) string {
	var config strings.Builder
	config.WriteString(providerConfig(f.server.URL, false))
	for _, kind := range kinds {
		filters, _ := listFilters(kind)
		fmt.Fprintf(&config, "\ndata %q \"test\" {\n  %s\n}\n", "serval_"+listName(kind), filters)
	}
	return config.String()
}

func (f *listFixture) serveHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	kind := ""
	for _, candidate := range listSourceKinds {
		if r.URL.Path == "/v2/"+dataSourcePaths[candidate] {
			kind = candidate
			break
		}
	}
	if kind == "" || r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer test-token" {
		f.unexpected = append(f.unexpected, r.Method+" "+r.URL.String())
		http.Error(w, `{"message":"unexpected request"}`, http.StatusBadRequest)
		return
	}
	token := r.URL.Query().Get("pageToken")
	_, expected := listFilters(kind)
	if kind != "approval_procedure" {
		expected.Set("pageSize", "1000")
	}
	if kind == "skill" {
		if f.mode == "default_skill_type" {
			expected.Del("skillType")
		} else if f.mode == "help_desk_skill_type" {
			expected.Set("skillType", "SKILL_TYPE_HELP_DESK")
		} else if f.mode == "unspecified_skill_type" {
			expected.Set("skillType", "SKILL_TYPE_UNSPECIFIED")
		}
	}
	if token != "" {
		expected.Set("pageToken", token)
	}
	if r.URL.Query().Encode() != expected.Encode() || token != "" && token != "next/+ =" {
		f.unexpected = append(f.unexpected, r.URL.String()+" expected "+expected.Encode())
		http.Error(w, `{"message":"unexpected filters or cursor"}`, http.StatusBadRequest)
		return
	}
	if f.requests[kind] == nil {
		f.requests[kind] = map[string]int{}
	}
	f.requests[kind][token]++
	if f.mode == "forbidden" {
		http.Error(w, `{"message":"forbidden"}`, http.StatusForbidden)
		return
	}
	if f.mode == "later_page_forbidden" && token != "" {
		http.Error(w, `{"message":"later page forbidden"}`, http.StatusForbidden)
		return
	}
	if f.mode == "malformed_items" {
		_, _ = w.Write([]byte(`{"data":"invalid"}`))
		return
	}
	if slices.Contains([]string{"empty", "null", "omitted"}, f.mode) {
		value := map[string]string{"empty": `{"data":[],"nextPageToken":""}`, "null": `{"data":null,"nextPageToken":null}`, "omitted": `{}`}[f.mode]
		_, _ = w.Write([]byte(value))
		return
	}
	first, last := 1, 2
	if kind == "approval_procedure" {
		first = 0
	}
	if kind == "user" {
		first, last = 1, 1001
	}
	if token != "" {
		first, last = 0, 1
	}
	if f.mode == "duplicate_identity" {
		first, last = 0, 1
	}
	items := []map[string]any{}
	if f.mode != "empty_first_page" || token != "" {
		for index := first; index < last; index++ {
			object := map[string]any{}
			for key, value := range f.objects[kind] {
				object[key] = value
			}
			object["id"] = fmt.Sprintf("%s-%04d", kind, index)
			if kind == "skill" && slices.Contains([]string{"default_skill_type", "help_desk_skill_type", "unspecified_skill_type"}, f.mode) {
				object["skillType"] = "SKILL_TYPE_HELP_DESK"
			}
			items = append(items, object)
		}
	}
	if f.reverse {
		slices.Reverse(items)
	}
	if kind == "approval_procedure" && f.mode == "duplicate_identity" {
		items = append(items, items[0])
	}
	next := ""
	if token == "" || f.mode == "repeated_cursor" {
		next = "next/+ ="
	}
	if kind == "approval_procedure" {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": items})
	} else {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": items, "nextPageToken": next})
	}
}

func (f *listFixture) setMode(mode string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mode = mode
}

func (f *listFixture) reversePages() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reverse = true
}

func (f *listFixture) assertRequests(t *testing.T, kinds ...string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.unexpected) != 0 {
		t.Errorf("unexpected API requests: %v", f.unexpected)
	}
	for _, kind := range kinds {
		if f.requests[kind][""] == 0 {
			t.Errorf("%s was never read", kind)
		}
		if kind != "approval_procedure" && !slices.Contains([]string{"empty", "null", "omitted", "malformed_items", "forbidden"}, f.mode) && f.requests[kind]["next/+ ="] == 0 {
			t.Errorf("%s never followed the cursor", kind)
		}
	}
}
