package acceptance_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestTerraformConnectedCatalogResources(t *testing.T) {
	terraformExecutable(t)
	fixture := newCatalogFixture(t)
	initial := catalogConfig(fixture.server.URL, false, "initial.example.test")
	updated := catalogConfig(fixture.server.URL, true, "initial.example.test")
	replaced := catalogConfig(fixture.server.URL, true, "replacement.example.test")
	addresses := []string{"serval_workspace.test", "serval_group.test", "serval_custom_service.test", "serval_access_policy.test", "serval_app_instance.test", "serval_app_instance.builtin", "serval_app_resource.test"}
	ids := map[string]string{}
	capture := func(state *terraform.State) error {
		for _, address := range addresses {
			ids[address] = state.RootModule().Resources[address].Primary.ID
		}
		return nil
	}
	sameIDs := func(state *terraform.State) error {
		for address, id := range ids {
			if got := state.RootModule().Resources[address].Primary.ID; got != id {
				return fmt.Errorf("%s changed identity: %s -> %s", address, id, got)
			}
		}
		return nil
	}
	steps := []resource.TestStep{
		{Config: initial, Check: resource.ComposeTestCheckFunc(capture,
			resource.TestCheckResourceAttr("serval_workspace.test", "prefix", "FIXTURE"),
			resource.TestCheckResourceAttr("serval_group.test", "externally_managed", "false"),
			resource.TestCheckResourceAttr("serval_group.test", "manager_workspace_ids.#", "0"),
			resource.TestCheckResourceAttr("serval_group.test", "user_ids.#", "2"),
			resource.TestCheckResourceAttr("serval_app_instance.test", "owners.user_ids.#", "0"),
			resource.TestCheckResourceAttr("serval_app_instance.test", "owners.group_ids.#", "0"),
			resource.TestCheckResourceAttr("serval_app_instance.builtin", "service", "github"),
			resource.TestCheckResourceAttr("serval_app_instance.builtin", "access_requests_enabled", "true"),
			resource.TestCheckResourceAttr("serval_app_instance.builtin", "default_access_policy_id", "workspace-default-policy"),
			resource.TestCheckResourceAttr("serval_app_resource.test", "owners.#", "0"),
			resource.TestCheckResourceAttr("serval_app_resource.test", "external_id", "external-resource-1"),
			resource.TestCheckResourceAttr("serval_access_policy.test", "max_access_minutes", "60"),
		), ConfigPlanChecks: emptyPlans()},
		{PreConfig: func() {
			fixture.mu.Lock()
			fixture.objects["app-instances"][ids["serval_app_instance.test"]]["owners"] = map[string]any{
				"userIds": []any{"owner-1", "owner-2"}, "groupIds": []any{ids["serval_group.test"]},
			}
			resourceID := ids["serval_app_resource.test"]
			fixture.resourceOwners[resourceID] = catalogResourceOwners(resourceID, []any{
				map[string]any{"targetType": "ACCESS_RELATIONSHIP_TARGET_TYPE_USER", "targetId": "owner-1"},
				map[string]any{"targetType": "ACCESS_RELATIONSHIP_TARGET_TYPE_GROUP", "targetId": ids["serval_group.test"]},
			})
			fixture.mu.Unlock()
			fixture.reverseCollections()
		}, Config: initial, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
		{Config: updated, Check: resource.ComposeTestCheckFunc(sameIDs,
			resource.TestCheckNoResourceAttr("serval_workspace.test", "description"),
			resource.TestCheckResourceAttr("serval_group.test", "user_ids.#", "0"),
			resource.TestCheckResourceAttr("serval_app_instance.test", "owners.user_ids.#", "2"),
			resource.TestCheckResourceAttr("serval_app_instance.test", "owners.group_ids.#", "1"),
			resource.TestCheckResourceAttr("serval_app_instance.test", "access_requests_enabled", "false"),
			resource.TestCheckNoResourceAttr("serval_app_resource.test", "description"),
			resource.TestCheckNoResourceAttr("serval_app_resource.test", "external_id"),
			resource.TestCheckResourceAttr("serval_app_resource.test", "owners.#", "2"),
			resource.TestCheckResourceAttr("serval_access_policy.test", "description", ""),
			resource.TestCheckResourceAttr("serval_access_policy.test", "max_access_minutes", "0"),
			resource.TestCheckResourceAttr("serval_access_policy.test", "require_business_justification", "false"),
			resource.TestCheckResourceAttr("serval_access_policy.test", "require_form_confirmation", "false"),
			resource.TestCheckNoResourceAttr("serval_access_policy.test", "approval_procedure_id"),
		), ConfigPlanChecks: emptyPlans()},
	}
	for _, address := range addresses {
		steps = append(steps, resource.TestStep{ResourceName: address, ImportState: true, ImportStateVerify: true})
	}
	steps = append(steps, resource.TestStep{
		Config: replaced,
		ConfigPlanChecks: resource.ConfigPlanChecks{
			PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction("serval_app_instance.test", plancheck.ResourceActionReplace),
				plancheck.ExpectResourceAction("serval_app_resource.test", plancheck.ResourceActionReplace),
				plancheck.ExpectResourceAction("serval_custom_service.test", plancheck.ResourceActionNoop),
			}, PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		Check: func(state *terraform.State) error {
			for _, address := range []string{"serval_app_instance.test", "serval_app_resource.test"} {
				if state.RootModule().Resources[address].Primary.ID == ids[address] {
					return fmt.Errorf("%s retained identity after replacement", address)
				}
			}
			if state.RootModule().Resources["serval_custom_service.test"].Primary.ID != ids["serval_custom_service.test"] {
				return fmt.Errorf("replacing an app instance recreated its independently managed custom service")
			}
			return nil
		},
	})
	resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed, Steps: steps})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates["custom-services"] != 1 || fixture.creates["app-instances"] != 3 || fixture.creates["app-resources"] != 2 {
		t.Fatalf("unexpected creates: %v", fixture.creates)
	}
	if len(fixture.unexpected) != 0 {
		t.Fatalf("unexpected API requests: %v", fixture.unexpected)
	}
}

func TestTerraformUnmanagedCatalogFields(t *testing.T) {
	terraformExecutable(t)
	for _, tc := range []struct {
		name, kind, field string
		value             any
		check             resource.TestCheckFunc
	}{
		{"group_membership", "groups", "userIds", []any{"00000000-0000-4000-8000-000000000102"}, resource.TestCheckTypeSetElemAttr("serval_group.test", "user_ids.*", "00000000-0000-4000-8000-000000000102")},
		{"app_owners", "app-instances", "owners", map[string]any{"userIds": []any{"00000000-0000-4000-8000-000000000102"}, "groupIds": []any{}}, resource.TestCheckTypeSetElemAttr("serval_app_instance.test", "owners.user_ids.*", "00000000-0000-4000-8000-000000000102")},
		{"app_default_policy", "app-instances", "defaultAccessPolicyId", "00000000-0000-4000-8000-000000000106", resource.TestCheckResourceAttr("serval_app_instance.test", "default_access_policy_id", "00000000-0000-4000-8000-000000000106")},
		{"recommended_duration", "access-policies", "recommendedAccessMinutes", float64(45), resource.TestCheckResourceAttr("serval_access_policy.test", "recommended_access_minutes", "45")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newCatalogFixture(t)
			config := func(name string) string {
				return providerConfig(fixture.server.URL, false) + fmt.Sprintf(`
resource "serval_workspace" "test" { name = "Unmanaged settings workspace" }
resource "serval_group" "test" { name = %q }
resource "serval_access_policy" "test" {
  workspace_id = serval_workspace.test.id
  name = %q
}


resource "serval_app_instance" "test" {
  workspace_id = serval_workspace.test.id
  name = %q
  service = "github"
  external_service_instance_id = "unmanaged-fixture-org"
}
`, name+" group", name+" policy", name+" app")
			}
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
				Steps: []resource.TestStep{
					{Config: config("Initial"), ConfigPlanChecks: emptyPlans()},
					{PreConfig: func() {
						fixture.mu.Lock()
						defer fixture.mu.Unlock()
						fixture.rejectUnmanagedWrites = true
						for _, object := range fixture.objects[tc.kind] {
							object[tc.field] = tc.value
						}
					}, Config: config("Initial"), Check: tc.check, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
					{Config: config("Updated"), Check: tc.check, ConfigPlanChecks: emptyPlans()},
				},
			})
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			if len(fixture.unexpected) != 0 {
				t.Fatalf("unexpected API requests: %v", fixture.unexpected)
			}
		})
	}
}

func TestTerraformParentOwnersReadOnly(t *testing.T) {
	terraformExecutable(t)
	for _, tc := range []struct{ kind, fields, owners string }{
		{"app_instance", `workspace_id = "workspace-1"
  service = "github"
  external_service_instance_id = "fixture-org"`, `{ user_ids = [], group_ids = [] }`},
		{"app_resource", `app_instance_id = "app-1"
  resource_type = "custom"`, `[]`},
		{"app_resource_role", `resource_id = "resource-1"
  provisioning_method = { manual = { team_queue = {} } }`, `[]`},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			fixture := newCatalogFixture(t)
			config := providerConfig(fixture.server.URL, false) + fmt.Sprintf(`
resource "serval_%s" "test" {
  name = "Read-only parent owners"
  %s
  owners = %s
}
`, tc.kind, tc.fields, tc.owners)
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, ProtoV6ProviderFactories: factories(),
				Steps: []resource.TestStep{{Config: config, ExpectError: regexp.MustCompile(`(?s)(read-only|unconfigurable).*owners|owners.*(read-only|unconfigurable)`)}},
			})
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			if len(fixture.creates) != 0 || len(fixture.unexpected) != 0 {
				t.Fatalf("invalid owners caused API requests: creates=%v unexpected=%v", fixture.creates, fixture.unexpected)
			}
		})
	}
}

func catalogConfig(baseURL string, updated bool, externalInstanceID string) string {
	workspaceDescription := `description = "Managed workspace"`
	groupMembers := `["00000000-0000-4000-8000-000000000101", "00000000-0000-4000-8000-000000000102"]`
	appEnabled := "true"
	policyFields := `description = "Managed policy"
  max_access_minutes = 60
  require_business_justification = true
  require_form_confirmation = true
  approval_procedure_id = "00000000-0000-4000-8000-000000000105"`
	resourceFields := `description = "Managed resource"
  external_id = "external-resource-1"`
	name := "Initial"
	if updated {
		workspaceDescription, groupMembers, appEnabled, policyFields, resourceFields, name = "", "[]", "false", "", "", "Updated"
	}
	return providerConfig(baseURL, false) + fmt.Sprintf(`
resource "serval_workspace" "test" {
  name = %q
  %s
}
resource "serval_group" "test" {
  name = %q
  user_ids = %s
}
resource "serval_custom_service" "test" {
  workspace_id = serval_workspace.test.id
  name = "Catalog service"
  domain = "catalog.example.test"
}
resource "serval_access_policy" "test" {
  workspace_id = serval_workspace.test.id
  name = %q
  %s
}
resource "serval_app_instance" "test" {
  workspace_id = serval_workspace.test.id
  name = %q
  custom_service_id = serval_custom_service.test.id
  external_service_instance_id = %q
  default_access_policy_id = serval_access_policy.test.id
  access_requests_enabled = %s
}
resource "serval_app_instance" "builtin" {
  workspace_id = serval_workspace.test.id
  name = "GitHub"
  service = "github"
  external_service_instance_id = "fixture-org"
}
resource "serval_app_resource" "test" {
  app_instance_id = serval_app_instance.test.id
  name = %q
  resource_type = "custom"
  %s
}
`, name+" workspace", workspaceDescription, name+" group", groupMembers, name+" policy", policyFields, name+" app", externalInstanceID, appEnabled, name+" resource", resourceFields)
}

type catalogFixture struct {
	mu                    sync.Mutex
	server                *httptest.Server
	nextID                int
	objects               map[string]map[string]map[string]any
	resourceOwners        map[string][]any
	creates               map[string]int
	unexpected            []string
	rejectUnmanagedWrites bool
}

func newCatalogFixture(t *testing.T) *catalogFixture {
	t.Helper()
	f := &catalogFixture{objects: map[string]map[string]map[string]any{}, resourceOwners: map[string][]any{}, creates: map[string]int{}}
	for _, kind := range []string{"teams", "groups", "custom-services", "app-instances", "app-resources", "access-policies"} {
		f.objects[kind] = map[string]map[string]any{}
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(f.server.Close)
	return f
}

func (f *catalogFixture) serveHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v2/"), "/")
	if !strings.HasPrefix(r.URL.Path, "/v2/") || len(parts) > 2 || f.objects[parts[0]] == nil || r.Header.Get("Authorization") != "Bearer test-token" {
		f.reject(w, r, "unexpected route or authorization")
		return
	}
	kind, id := parts[0], ""
	if len(parts) == 2 {
		id = parts[1]
	}
	expectedQuery := ""
	if kind == "app-instances" && r.Method == http.MethodDelete {
		expectedQuery = "preserveCustomService=true"
	}
	if r.URL.Query().Encode() != expectedQuery {
		f.reject(w, r, "unexpected query: expected "+expectedQuery)
		return
	}
	var body map[string]any
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			f.reject(w, r, err.Error())
			return
		}
		if _, included := body["id"]; included {
			f.reject(w, r, "path ID must not be sent in body")
			return
		}
		if _, included := body["owners"]; included && (kind == "app-instances" || kind == "app-resources") {
			f.reject(w, r, "computed owners must not be sent in parent create or update")
			return
		}
	}
	object := f.objects[kind][id]
	switch r.Method {
	case http.MethodPost:
		if id != "" {
			f.reject(w, r, "create with object ID")
			return
		}
		f.nextID++
		id = fmt.Sprintf("00000000-0000-4000-8000-%012d", f.nextID)
		var err error
		object, err = f.create(kind, id, body)
		if err != nil {
			f.reject(w, r, err.Error())
			return
		}
		f.objects[kind][id] = object
		f.creates[kind]++
	case http.MethodPut:
		if object == nil {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"missing object"}`))
			return
		}
		if err := f.update(kind, id, object, body); err != nil {
			f.reject(w, r, err.Error())
			return
		}
	case http.MethodGet:
		if object == nil {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"missing object"}`))
			return
		}
	case http.MethodDelete:
		if object == nil {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"missing object"}`))
			return
		}
		if kind == "custom-services" {
			for _, app := range f.objects["app-instances"] {
				if app["customServiceId"] == id {
					f.reject(w, r, "custom service deleted before its app")
					return
				}
			}
		}
		delete(f.objects[kind], id)
		delete(f.resourceOwners, id)
		_, _ = w.Write([]byte(`{}`))
		return
	default:
		f.reject(w, r, "unsupported HTTP method")
		return
	}
	envelope := map[string]any{"data": object}
	if kind == "app-resources" && r.Method == http.MethodGet {
		envelope["owners"] = f.resourceOwners[id]
	}
	_ = json.NewEncoder(w).Encode(envelope)
}

func (f *catalogFixture) create(kind, id string, body map[string]any) (map[string]any, error) {
	if name, ok := body["name"].(string); !ok || name == "" {
		return nil, fmt.Errorf("name required")
	}
	object := map[string]any{"id": id, "name": body["name"]}
	switch kind {
	case "teams":
		object["organizationId"], object["createdAt"], object["color"], object["branchedFromTeamId"] = "fixture-org", "2026-01-01T00:00:00Z", nil, nil
		object["prefix"], object["description"] = "FIXTURE", nil
		copyCatalogFields(object, body, "prefix")
		copyCatalogNullableStrings(object, body, "description")
	case "groups":
		object["organizationId"], object["createdAt"], object["deletedAt"] = "fixture-org", "2026-01-01T00:00:00Z", nil
		object["scopedId"], object["managerTeamIds"], object["configurationTeamId"] = "grp_abcdefghijklmnopqrstuv", []any{}, nil
		object["externallyManaged"], object["membersOmitted"], object["userIds"] = false, false, []any{}
		copyCatalogFields(object, body, "scopedId")
		if managerID, ok := body["managerTeamId"].(string); ok {
			if f.objects["teams"][managerID] == nil {
				return nil, fmt.Errorf("managing workspace must exist before group")
			}
			object["managerTeamIds"], object["configurationTeamId"] = []any{managerID}, managerID
		}
		if _, ok := body["userIds"]; ok {
			return nil, fmt.Errorf("membership must use presence-preserving members wrapper")
		}
		if members, ok := body["members"].(map[string]any); ok {
			object["userIds"] = members["userIds"]
		}
	case "custom-services":
		object["teamId"], object["domain"], object["scopedId"] = body["teamId"], body["domain"], "csvc_abcdefghijklmnopqrstuv"
		if f.objects["teams"][fmt.Sprint(body["teamId"])] == nil {
			return nil, fmt.Errorf("workspace must exist before custom service")
		}
		copyCatalogFields(object, body, "scopedId")
	case "access-policies":
		object["teamId"], object["scopedId"] = body["teamId"], "apo_abcdefghijklmnopqrstuv"
		object["description"], object["maxAccessMinutes"], object["recommendedAccessMinutes"] = "", float64(0), nil
		object["requireBusinessJustification"], object["requireFormConfirmation"], object["requireOnBehalfOfConfirmation"], object["approvalProcedureId"] = false, false, false, nil
		copyCatalogFields(object, body, "scopedId", "description", "maxAccessMinutes", "recommendedAccessMinutes", "requireBusinessJustification", "requireFormConfirmation", "requireOnBehalfOfConfirmation")
		copyCatalogNullableStrings(object, body, "approvalProcedureId")
	case "app-instances":
		if (body["service"] == nil) == (body["customServiceId"] == nil) {
			return nil, fmt.Errorf("exactly one service type required")
		}
		if f.objects["teams"][fmt.Sprint(body["teamId"])] == nil {
			return nil, fmt.Errorf("workspace must exist before app")
		}
		object["teamId"], object["externalServiceInstanceId"] = body["teamId"], body["externalServiceInstanceId"]
		object["defaultAccessPolicyId"], object["accessRequestsEnabled"] = "workspace-default-policy", true
		object["integrationIds"], object["owners"], object["customServiceName"], object["routeDirectFromWorker"], object["a2aAgentCard"] = []any{}, map[string]any{"userIds": []any{}, "groupIds": []any{}}, "", false, nil
		if serviceID, ok := body["customServiceId"].(string); ok {
			service := f.objects["custom-services"][serviceID]
			if service == nil {
				return nil, fmt.Errorf("custom service must exist before app")
			}
			object["customServiceId"], object["customServiceName"] = serviceID, service["name"]
		} else {
			object["service"] = body["service"]
		}
		copyCatalogFields(object, body, "defaultAccessPolicyId", "accessRequestsEnabled")
		if owners, ok := body["owners"].(map[string]any); ok {
			object["owners"] = catalogAppOwners(owners)
		}
	case "app-resources":
		if body["resourceType"] != "custom" {
			return nil, fmt.Errorf("fixture only supports authored custom app resources")
		}
		if f.objects["app-instances"][fmt.Sprint(body["appInstanceId"])] == nil {
			return nil, fmt.Errorf("app must exist before resource")
		}
		object["appInstanceId"], object["resourceType"], object["scopedId"] = body["appInstanceId"], "custom", "ar_abcdefghijklmnopqrstuv"
		object["description"], object["externalId"] = nil, nil
		copyCatalogFields(object, body, "scopedId")
		copyCatalogNullableStrings(object, body, "description", "externalId")
		f.resourceOwners[id] = catalogResourceOwners(id, body["owners"])
	}
	return object, nil
}

func (f *catalogFixture) update(kind, id string, object, body map[string]any) error {
	if f.rejectUnmanagedWrites {
		for _, field := range map[string][]string{
			"groups":          {"members", "userIds"},
			"app-instances":   {"owners", "defaultAccessPolicyId"},
			"access-policies": {"recommendedAccessMinutes"},
		}[kind] {
			if _, included := body[field]; included {
				return fmt.Errorf("unconfigured %s field %s was replayed during an unrelated update", kind, field)
			}
		}
	}
	switch kind {
	case "teams":
		copyCatalogFields(object, body, "name", "prefix")
		copyCatalogNullableStrings(object, body, "description")
	case "groups":
		if _, ok := body["managerTeamId"]; ok {
			return fmt.Errorf("group ownership cannot be changed in an update")
		}
		copyCatalogFields(object, body, "name", "scopedId")
		if _, ok := body["userIds"]; ok {
			return fmt.Errorf("membership must use presence-preserving members wrapper")
		}
		if members, ok := body["members"].(map[string]any); ok {
			object["userIds"] = members["userIds"]
		}
	case "custom-services":
		copyCatalogFields(object, body, "name", "domain", "scopedId")
	case "access-policies":
		copyCatalogFields(object, body, "name", "description", "maxAccessMinutes", "recommendedAccessMinutes", "requireBusinessJustification", "requireFormConfirmation", "requireOnBehalfOfConfirmation", "scopedId")
		copyCatalogNullableStrings(object, body, "approvalProcedureId")
	case "app-instances":
		copyCatalogFields(object, body, "name", "externalServiceInstanceId", "accessRequestsEnabled", "defaultAccessPolicyId")
		if owners, ok := body["owners"].(map[string]any); ok {
			object["owners"] = catalogAppOwners(owners)
		}
	case "app-resources":
		copyCatalogFields(object, body, "name", "scopedId")
		copyCatalogNullableStrings(object, body, "description", "externalId")
		if owners, ok := body["owners"].(map[string]any); ok {
			f.resourceOwners[id] = catalogResourceOwners(id, owners["owners"])
		}
	}
	return nil
}

func copyCatalogFields(destination, source map[string]any, fields ...string) {
	for _, field := range fields {
		if value, exists := source[field]; exists {
			destination[field] = value
		}
	}
}

func copyCatalogNullableStrings(destination, source map[string]any, fields ...string) {
	for _, field := range fields {
		if value, exists := source[field]; exists {
			if value == "" {
				destination[field] = nil
			} else {
				destination[field] = value
			}
		}
	}
}

func catalogAppOwners(input map[string]any) map[string]any {
	result := map[string]any{"userIds": []any{}, "groupIds": []any{}}
	copyCatalogFields(result, input, "userIds", "groupIds")
	return result
}

func catalogResourceOwners(id string, input any) []any {
	result := []any{}
	owners, _ := input.([]any)
	for _, owner := range owners {
		target := owner.(map[string]any)
		result = append(result, map[string]any{
			"id": "owner-" + fmt.Sprint(target["targetId"]), "createdAt": "2026-01-01T00:00:00Z",
			"targetId": target["targetId"], "targetType": target["targetType"], "subjectId": id,
			"subjectType": "ACCESS_RELATIONSHIP_SUBJECT_TYPE_RESOURCE", "relationshipType": "ACCESS_RELATIONSHIP_TYPE_OWNER",
		})
	}
	return result
}

func (f *catalogFixture) reverseCollections() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, group := range f.objects["groups"] {
		if members, ok := group["userIds"].([]any); ok {
			slices.Reverse(members)
		}
	}
	for _, app := range f.objects["app-instances"] {
		owners := app["owners"].(map[string]any)
		for _, field := range []string{"userIds", "groupIds"} {
			if ids, ok := owners[field].([]any); ok {
				slices.Reverse(ids)
			}
		}
	}
	for _, owners := range f.resourceOwners {
		slices.Reverse(owners)
	}
}

func (f *catalogFixture) reject(w http.ResponseWriter, r *http.Request, reason string) {
	f.unexpected = append(f.unexpected, r.Method+" "+r.URL.String()+": "+reason)
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]any{"message": reason})
}

func (f *catalogFixture) checkDestroyed(_ *terraform.State) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for kind, objects := range f.objects {
		if len(objects) != 0 {
			return fmt.Errorf("%s leaked %d objects", kind, len(objects))
		}
	}
	return nil
}
