package acceptance_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

var dataSourcePaths = map[string]string{
	"app_instance": "app-instances", "app_resource": "app-resources", "app_resource_role": "app-resource-roles",
	"access_policy": "access-policies", "approval_procedure": "approval-procedures", "workflow": "workflows",
	"form": "forms", "skill": "skills", "custom_service": "custom-services", "workspace": "teams",
	"group": "groups", "access_profile": "access-profiles", "access_profile_grant": "access-profile-grants",
	"user": "users", "access_request": "access-requests", "workflow_run": "workflow-runs",
	"schedule": "schedules", "sla_definition": "sla-definitions",
}

func TestTerraformKnownIDDataSources(t *testing.T) {
	terraformExecutable(t)
	fixture := newDataSourceFixture(t)
	checks := []resource.TestCheckFunc{}
	kinds := make([]string, 0, len(dataSourcePaths))
	for kind := range dataSourcePaths {
		kinds = append(kinds, kind)
		checks = append(checks, dataSourceAttr(kind, "id", fixture.id(kind)))
	}
	sort.Strings(kinds)
	checks = append(checks,
		dataSourceAttr("schedule", "workspace_id", fixture.id("workspace")),
		dataSourceAttr("schedule", "weekly_hours.monday.0.start", "10:00"),
		dataSourceAttr("sla_definition", "schedule_id", fixture.id("schedule")),
		dataSourceAttr("sla_definition", "pause_conditions.0.priority", "7"),
		dataSourceAttr("sla_definition", "pause_conditions.1.priority", "1"),
		dataSourceAttr("app_instance", "workspace_id", fixture.id("workspace")),
		dataSourceAttr("app_instance", "custom_service_id", fixture.id("custom_service")),
		dataSourceAttr("app_instance", "access_requests_enabled", "false"),
		dataSourceAttr("app_instance", "owners.user_ids.0", fixture.id("user")),
		dataSourceAttr("app_instance", "integration_ids.#", "2"),
		dataSourceAttr("app_instance", "route_direct_from_worker", "true"),
		dataSourceAttr("app_resource", "app_instance_id", fixture.id("app_instance")),
		dataSourceAttr("app_resource", "external_id", "external-group-42"),
		dataSourceAttr("app_resource", "owners.0.target_id", fixture.id("user")),
		dataSourceNull("app_resource", "description"),
		dataSourceAttr("app_resource_role", "resource_id", fixture.id("app_resource")),
		dataSourceAttr("app_resource_role", "is_ingested", "true"),
		dataSourceAttr("app_resource_role", "external_data", `{"source":"fixture"}`),
		resource.TestCheckTypeSetElemAttr(dataSourceAddress("app_resource_role"), "provisioning_method.linked_roles.linked_role_ids.*", "linked-role-a"),
		resource.TestCheckTypeSetElemAttr(dataSourceAddress("app_resource_role"), "provisioning_method.linked_roles.linked_role_ids.*", "linked-role-b"),
		dataSourceAttr("app_resource_role", "owners.#", "0"),
		dataSourceNull("app_resource_role", "access_policy_id"),
		dataSourceAttr("access_policy", "workspace_id", fixture.id("workspace")),
		dataSourceAttr("access_policy", "recommended_access_minutes", "0"),
		dataSourceAttr("access_policy", "require_business_justification", "false"),
		dataSourceAttr("access_policy", "approval_procedure_id", fixture.id("approval_procedure")),
		dataSourceAttr("access_policy", "description", ""),
		dataSourceAttr("approval_procedure", "timeout_seconds", "3600"),
		resource.TestCheckTypeSetElemNestedAttrs(dataSourceAddress("approval_procedure"), "steps.0.approvers.*", map[string]string{"group.group_id": fixture.id("group"), "group.min_approvals": "2", "notify": "true"}),
		dataSourceAttr("approval_procedure", "steps.0.fallback.escalate_after_seconds", "300"),
		resource.TestCheckTypeSetElemNestedAttrs(dataSourceAddress("approval_procedure"), "steps.0.fallback.step.approvers.*", map[string]string{"user.user_id": fixture.id("user"), "notify": "false"}),
		dataSourceAttr("workflow", "name", "Published workflow"),
		dataSourceAttr("workflow", "content", "published workflow content"),
		dataSourceAttr("workflow", "show_in_service_catalog", "true"),
		dataSourceAttr("workflow", "require_form_confirmation", "false"),
		dataSourceAttr("workflow", "workspace_id", fixture.id("workspace")),
		dataSourceAttr("form", "name", "Published form"),
		dataSourceAttr("form", "content", "published form content"),
		dataSourceAttr("form", "is_enabled", "false"),
		dataSourceAttr("form", "workflow_ids.0", fixture.id("workflow")),
		dataSourceAttr("skill", "name", "Published skill"),
		dataSourceAttr("skill", "content", "published skill content"),
		dataSourceAttr("skill", "skill_type", "SKILL_TYPE_CATALYST"),
		dataSourceAttr("skill", "should_always_use", "false"),
		dataSourceAttr("skill", "channel_filter.channels.1", "AGENT_CHANNEL_VOICE"),
		dataSourceAttr("custom_service", "domain", "internal.example.test"),
		dataSourceAttr("custom_service", "workspace_id", fixture.id("workspace")),
		dataSourceAttr("workspace", "organization_id", "fixture-organization"),
		dataSourceAttr("workspace", "branched_from_workspace_id", "parent-workspace"),
		dataSourceAttr("workspace", "prefix", "ENG"),
		dataSourceAttr("group", "organization_id", "fixture-organization"),
		dataSourceAttr("group", "manager_workspace_ids.0", fixture.id("workspace")),
		dataSourceAttr("group", "user_ids.0", fixture.id("user")),
		dataSourceAttr("group", "externally_managed", "true"),
		dataSourceAttr("group", "members_omitted", "false"),
		dataSourceAttr("group", "access.viewer_team_ids.0", fixture.id("workspace")),
		dataSourceNull("group", "configuration_workspace_id"),
		dataSourceAttr("access_profile", "workspace_id", fixture.id("workspace")),
		dataSourceAttr("access_profile", "is_workspace_default", "false"),
		dataSourceAttr("access_profile", "matching_criteria.groups.included_group_ids.0", fixture.id("group")),
		dataSourceAttr("access_profile", "birthright.enabled", "false"),
		dataSourceAttr("access_profile", "birthright.unmatch_action", "ACCESS_PROFILE_UNMATCH_ACTION_REVOKE"),
		dataSourceAttr("access_profile", "access_bundles.access_bundle_ids.#", "0"),
		dataSourceAttr("access_profile_grant", "access_profile_id", fixture.id("access_profile")),
		dataSourceAttr("access_profile_grant", "app_resource_role_id", fixture.id("app_resource_role")),
		dataSourceAttr("access_profile_grant", "tracks_workspace_default_access_profile", "false"),
		dataSourceNull("access_profile_grant", "workflow_id"),
		dataSourceAttr("user", "email", "owner@example.test"),
		dataSourceAttr("user", "department", "Engineering"),
		dataSourceAttr("user", "timezone", "America/New_York"),
		dataSourceNull("user", "deactivated_at"),
		dataSourceAttr("access_request", "workspace_id", fixture.id("workspace")),
		dataSourceAttr("access_request", "requested_role_id", fixture.id("app_resource_role")),
		dataSourceAttr("access_request", "time_allocations.0.requested_minutes", "45"),
		dataSourceAttr("access_request", "time_allocations.0.approval_request_id", "approval-request-1"),
		dataSourceNull("access_request", "time_allocations.0.approved_minutes"),
		dataSourceAttr("workflow_run", "workspace_id", fixture.id("workspace")),
		dataSourceAttr("workflow_run", "workflow_id", fixture.id("workflow")),
		dataSourceAttr("workflow_run", "parent_workflow_run_step_number", "9007199254740993"),
		dataSourceAttr("workflow_run", "output", `{"ok":false,"count":0}`),
		dataSourceNull("workflow_run", "target_user_id"),
	)
	config := fixture.config(kinds...)
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{Config: config, Check: resource.ComposeTestCheckFunc(checks...), ConfigPlanChecks: emptyPlans()},
			{Config: config, PlanOnly: true},
		},
	})
	fixture.assertReadOnly(t, kinds...)
}

func TestTerraformKnownIDDataSourceErrors(t *testing.T) {
	terraformExecutable(t)
	for _, tc := range []struct {
		kind   string
		status int
	}{
		{"workspace", http.StatusNotFound}, {"workflow", http.StatusUnauthorized},
		{"group", http.StatusForbidden}, {"access_request", http.StatusInternalServerError},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			fixture := newDataSourceFixture(t)
			config := fixture.config(tc.kind)
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, ProtoV6ProviderFactories: factories(),
				Steps: []resource.TestStep{
					{Config: config, Check: dataSourceAttr(tc.kind, "id", fixture.id(tc.kind))},
					{PreConfig: func() { fixture.setStatus(tc.kind, tc.status) }, Config: config, PlanOnly: true, ExpectError: regexp.MustCompile(fmt.Sprintf("(?i)(%d|not found)", tc.status))},
					{PreConfig: func() { fixture.setStatus(tc.kind, 0) }, Config: config, Check: dataSourceAttr(tc.kind, "id", fixture.id(tc.kind)), ConfigPlanChecks: emptyPlans()},
				},
			})
			fixture.assertReadOnly(t, tc.kind)
		})
	}
}

func TestTerraformPublishedDataSourceViews(t *testing.T) {
	terraformExecutable(t)
	for _, kind := range []string{"workflow", "form", "skill"} {
		t.Run(kind, func(t *testing.T) {
			fixture := newDataSourceFixture(t)
			config := fixture.config(kind)
			identity := resource.ComposeTestCheckFunc(
				dataSourceAttr(kind, "id", fixture.id(kind)),
				dataSourceAttr(kind, "workspace_id", fixture.id("workspace")),
				resource.TestCheckResourceAttrSet(dataSourceAddress(kind), "scoped_id"),
			)
			unpublished := resource.ComposeTestCheckFunc(identity, dataSourceNull(kind, "content"), dataSourceNull(kind, "name"))
			published := resource.ComposeTestCheckFunc(identity, dataSourceAttr(kind, "content", "published "+kind+" content"))
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, ProtoV6ProviderFactories: factories(),
				Steps: []resource.TestStep{
					{Config: config, Check: published},
					{PreConfig: func() { fixture.setPublication(kind, `{}`) }, Config: config, Check: unpublished},
					{PreConfig: func() { fixture.setPublication(kind, `{"data":null}`) }, Config: config, Check: unpublished},
					{PreConfig: func() { fixture.setPublication(kind, "") }, Config: config, PlanOnly: true, ExpectError: regexp.MustCompile(`(?i)(publishedConfiguration|published.configuration|response.view|view envelope)`)},
					{PreConfig: func() { fixture.setPublication(kind, `null`) }, Config: config, PlanOnly: true, ExpectError: regexp.MustCompile(`(?i)(publishedConfiguration|published.configuration|response.view|view envelope)`)},
					{PreConfig: func() { fixture.restore(kind) }, Config: config, Check: published, ConfigPlanChecks: emptyPlans()},
				},
			})
			fixture.assertReadOnly(t, kind)
		})
	}
}

func TestTerraformKnownIDDataSourceIdentityMismatch(t *testing.T) {
	terraformExecutable(t)
	fixture := newDataSourceFixture(t)
	config := fixture.config("custom_service")
	fixture.responses["custom_service"] = json.RawMessage(strings.Replace(string(fixture.original["custom_service"]), fixture.id("custom_service"), "unexpected-object-id", 1))
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{Config: config, ExpectError: regexp.MustCompile(`(?i)(identity|identifier|mismatch|unexpected-object-id)`)},
			{PreConfig: func() { fixture.restore("custom_service") }, Config: config, Check: dataSourceAttr("custom_service", "id", fixture.id("custom_service"))},
		},
	})
	fixture.assertReadOnly(t, "custom_service")
}

func TestTerraformWorkflowRunIntegerEncoding(t *testing.T) {
	terraformExecutable(t)
	fixture := newDataSourceFixture(t)
	config := fixture.config("workflow_run")
	check := dataSourceAttr("workflow_run", "parent_workflow_run_step_number", "9007199254740993")
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{Config: config, Check: check},
			{PreConfig: func() {
				fixture.mu.Lock()
				defer fixture.mu.Unlock()
				fixture.responses["workflow_run"] = json.RawMessage(strings.Replace(string(fixture.original["workflow_run"]), `"9007199254740993"`, `9007199254740993`, 1))
			}, Config: config, Check: check, ConfigPlanChecks: emptyPlans()},
		},
	})
	fixture.assertReadOnly(t, "workflow_run")
}

func TestTerraformSkillDataSourceKinds(t *testing.T) {
	terraformExecutable(t)
	fixture := newDataSourceFixture(t)
	config := fixture.config("skill")
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{Config: config, Check: dataSourceAttr("skill", "skill_type", "SKILL_TYPE_CATALYST")},
			{PreConfig: func() {
				fixture.mu.Lock()
				defer fixture.mu.Unlock()
				fixture.responses["skill"] = json.RawMessage(strings.Replace(string(fixture.original["skill"]), "SKILL_TYPE_CATALYST", "SKILL_TYPE_HELP_DESK", 1))
			}, Config: config, Check: resource.ComposeTestCheckFunc(
				dataSourceAttr("skill", "id", fixture.id("skill")),
				dataSourceAttr("skill", "skill_type", "SKILL_TYPE_HELP_DESK"),
				dataSourceAttr("skill", "content", "published skill content"),
			), ConfigPlanChecks: emptyPlans()},
		},
	})
	fixture.assertReadOnly(t, "skill")
}

func dataSourceAddress(kind string) string { return "data.serval_" + kind + ".test" }

func dataSourceAttr(kind, field, value string) resource.TestCheckFunc {
	return resource.TestCheckResourceAttr(dataSourceAddress(kind), field, value)
}

func dataSourceNull(kind, field string) resource.TestCheckFunc {
	return resource.TestCheckNoResourceAttr(dataSourceAddress(kind), field)
}

type dataSourceFixture struct {
	mu         sync.Mutex
	server     *httptest.Server
	original   map[string]json.RawMessage
	responses  map[string]json.RawMessage
	statuses   map[string]int
	reads      map[string]int
	unexpected []string
}

func newDataSourceFixture(t *testing.T) *dataSourceFixture {
	t.Helper()
	data, err := os.ReadFile("testdata/datasources.json")
	if err != nil {
		t.Fatal(err)
	}
	f := &dataSourceFixture{original: map[string]json.RawMessage{}, responses: map[string]json.RawMessage{}, statuses: map[string]int{}, reads: map[string]int{}}
	if err := json.Unmarshal(data, &f.original); err != nil {
		t.Fatal(err)
	}
	for kind, body := range f.original {
		f.responses[kind] = body
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(f.server.Close)
	return f
}

func (f *dataSourceFixture) id(kind string) string {
	var envelope struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(f.original[kind], &envelope); err != nil {
		panic(err)
	}
	return envelope.Data.ID
}

func (f *dataSourceFixture) config(kinds ...string) string {
	config := providerConfig(f.server.URL, false)
	for _, kind := range kinds {
		config += fmt.Sprintf("\ndata %q %q {\n  id = %q\n}\n", "serval_"+kind, "test", f.id(kind))
	}
	return config
}

func (f *dataSourceFixture) serveHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer test-token" {
		f.unexpected = append(f.unexpected, r.Method+" "+r.URL.String()+" (method or authorization)")
		http.Error(w, `{"message":"unexpected request"}`, http.StatusBadRequest)
		return
	}
	for kind, path := range dataSourcePaths {
		if r.URL.Path != "/v2/"+path+"/"+f.id(kind) {
			continue
		}
		query := ""
		switch kind {
		case "app_resource_role":
			query = "includeDeleted=false"
		case "workflow", "form", "skill":
			query = "includePublished=true"
		}
		if r.URL.Query().Encode() != query {
			f.unexpected = append(f.unexpected, r.URL.String()+" (expected query "+query+")")
			http.Error(w, `{"message":"unexpected query"}`, http.StatusBadRequest)
			return
		}
		f.reads[kind]++
		if status := f.statuses[kind]; status != 0 {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"fixture read failed"}`))
			return
		}
		_, _ = w.Write(f.responses[kind])
		return
	}
	f.unexpected = append(f.unexpected, r.Method+" "+r.URL.String())
	http.Error(w, `{"message":"unexpected path"}`, http.StatusNotFound)
}

func (f *dataSourceFixture) setStatus(kind string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statuses[kind] = status
}

func (f *dataSourceFixture) setPublication(kind, wrapper string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(f.original[kind], &envelope); err != nil {
		panic(err)
	}
	if wrapper == "" {
		delete(envelope, "publishedConfiguration")
	} else {
		envelope["publishedConfiguration"] = json.RawMessage(wrapper)
	}
	if wrapper == `{}` || wrapper == `{"data":null}` {
		var object map[string]json.RawMessage
		if err := json.Unmarshal(envelope["data"], &object); err != nil {
			panic(err)
		}
		object["isPublished"] = json.RawMessage(`false`)
		data, err := json.Marshal(object)
		if err != nil {
			panic(err)
		}
		envelope["data"] = data
	}
	body, err := json.Marshal(envelope)
	if err != nil {
		panic(err)
	}
	f.responses[kind] = body
}

func (f *dataSourceFixture) restore(kind string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.responses[kind] = f.original[kind]
}

func (f *dataSourceFixture) assertReadOnly(t *testing.T, kinds ...string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.unexpected) != 0 {
		t.Errorf("unexpected API requests: %v", f.unexpected)
	}
	for _, kind := range kinds {
		if f.reads[kind] == 0 {
			t.Errorf("%s was not read", kind)
		}
	}
}
