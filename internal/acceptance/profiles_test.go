package acceptance_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const profileAddress = "serval_access_profile.test"
const profileID = "00000000-0000-4000-8000-000000000501"
const profileWorkspaceID = "00000000-0000-4000-8000-000000000500"
const profileRoleID = "00000000-0000-4000-8000-000000000502"
const profileGroupID = "00000000-0000-4000-8000-000000000503"
const profileGroupTwoID = "00000000-0000-4000-8000-000000000504"

func TestTerraformAccessProfilesAndIndependentGrants(t *testing.T) {
	terraformExecutable(t)
	f := newProfileFixture(t)
	initial := profileConfig(f.server.URL, "Initial", false)
	enabled := profileConfig(f.server.URL, "Enabled", false)
	disabled := profileConfig(f.server.URL, "Disabled", false)
	ids := map[string]string{}
	addresses := []string{profileAddress, "serval_access_profile_grant.role", "serval_access_profile_grant.workflow", "serval_access_profile_grant.form", "serval_access_profile_grant.skill"}
	steps := []resource.TestStep{
		{Config: initial, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
			func(state *terraform.State) error {
				for _, address := range addresses {
					ids[address] = state.RootModule().Resources[address].Primary.ID
				}
				return nil
			},
			resource.TestCheckResourceAttr(profileAddress, "matching_criteria.groups.included_group_ids.#", "2"),
			resource.TestCheckResourceAttr(profileAddress, "matching_criteria.current_workspace.workspace_roles.#", "2"),
			resource.TestCheckResourceAttr(profileAddress, "matching_criteria.current_workspace.custom_roles.custom_role_ids.#", "0"),
			resource.TestCheckResourceAttr(profileAddress, "matching_criteria.attributes.criteria.#", "2"),
			resource.TestCheckTypeSetElemNestedAttrs(profileAddress, "matching_criteria.attributes.criteria.*", map[string]string{"attribute_key": "department", "operator": "ACCESS_PROFILE_ATTRIBUTE_OPERATOR_IS_NONE_OF", "condition_group": "0", "match_values.#": "2"}),
			resource.TestCheckResourceAttr(profileAddress, "birthright.enabled", "false"),
			resource.TestCheckResourceAttr("serval_access_profile_grant.role", "tracks_workspace_default_access_profile", "false"),
		)},
		{PreConfig: f.reverseCollections, Config: initial, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
	}
	for _, address := range addresses {
		steps = append(steps, resource.TestStep{ResourceName: address, ImportState: true, ImportStateVerify: true})
	}
	steps = append(steps,
		resource.TestStep{Config: enabled, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
			resource.TestCheckNoResourceAttr(profileAddress, "description"),
			resource.TestCheckNoResourceAttr(profileAddress, "matching_criteria.current_workspace.workspace_roles.#"),
			resource.TestCheckResourceAttr(profileAddress, "matching_criteria.groups.included_group_ids.#", "0"),
			resource.TestCheckResourceAttr(profileAddress, "matching_criteria.attributes.criteria.#", "0"),
			resource.TestCheckResourceAttr(profileAddress, "birthright.enabled", "true"),
			resource.TestCheckResourceAttr(profileAddress, "birthright.app_resource_roles.#", "1"),
			resource.TestCheckResourceAttr(profileAddress, "birthright.matching_criteria.attributes.criteria.#", "2"),
			resource.TestCheckResourceAttr(profileAddress, "birthright.matching_criteria.current_workspace.workspace_roles.#", "1"),
		)},
		resource.TestStep{ResourceName: profileAddress, ImportState: true, ImportStateVerify: true},
		resource.TestStep{Config: disabled, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(profileAddress, "birthright.enabled", "false"),
			resource.TestCheckResourceAttr(profileAddress, "birthright.app_resource_roles.#", "0"),
			resource.TestCheckResourceAttr(profileAddress, "birthright.matching_criteria.groups.included_group_ids.#", "0"),
			resource.TestCheckResourceAttr(profileAddress, "birthright.matching_criteria.attributes.criteria.#", "0"),
			resource.TestCheckNoResourceAttr(profileAddress, "birthright.matching_criteria.current_workspace.workspace_roles.#"),
		)},
		resource.TestStep{Config: profileConfig(f.server.URL, "Disabled", true), ConfigPlanChecks: resource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction("serval_access_profile_grant.workflow", plancheck.ResourceActionReplace), plancheck.ExpectResourceAction(profileAddress, plancheck.ResourceActionNoop)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		}, Check: func(state *terraform.State) error {
			for _, address := range addresses {
				got := state.RootModule().Resources[address].Primary.ID
				if address == "serval_access_profile_grant.workflow" {
					if got == ids[address] {
						return fmt.Errorf("changed grant target retained identity %s", got)
					}
				} else if got != ids[address] {
					return fmt.Errorf("unrelated %s changed identity", address)
				}
			}
			return nil
		}},
	)
	resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.checkDestroyed, Steps: steps})
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.profileCreates != 1 || f.profileUpdates != 2 || f.grantCreates != 5 || f.grantDeletes != 5 {
		t.Fatalf("unexpected mutations: profile create=%d update=%d; grant create=%d delete=%d", f.profileCreates, f.profileUpdates, f.grantCreates, f.grantDeletes)
	}
}

func TestTerraformAccessProfileRequiresExplicitNestedFields(t *testing.T) {
	for _, tt := range []struct{ name, remove, replacement string }{
		{"criterion_condition_group", ", condition_group = 0", ""},
		{"criterion_match_values", ", match_values = []", ""},
		{"birthright_action", `    unmatch_action = "ACCESS_PROFILE_UNMATCH_ACTION_REVOKE"`, ""},
		{"birthright_roles", "    app_resource_roles = []", ""},
		{"bundle_ids", `  name = "Initial"`, "  name = \"Initial\"\n  access_bundles = {}"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			terraformExecutable(t)
			f := newProfileFixture(t)
			config := profileConfig(f.server.URL, "Initial", false)
			config = strings.Split(config, `resource "serval_access_profile_grant"`)[0]
			config = strings.ReplaceAll(config, tt.remove, tt.replacement)
			resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.checkDestroyed, Steps: []resource.TestStep{{Config: config, ExpectError: regexp.MustCompile(`(?i)(required|must be specified)`)}}})
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.profileCreates != 0 {
				t.Fatal("incomplete configuration reached the API")
			}
		})
	}
}

func TestTerraformAccessProfileOmittedSettingsRemainUnmanaged(t *testing.T) {
	for _, field := range []string{"birthright", "accessBundles"} {
		t.Run(field, func(t *testing.T) {
			terraformExecutable(t)
			f := newProfileFixture(t)
			f.omitOptionalSettings = true
			config := providerConfig(f.server.URL, false) + fmt.Sprintf(`
resource "serval_access_profile" "test" {
  workspace_id = %q
  name = "Disabled"
  matching_criteria = {}
}
`, profileWorkspaceID)
			resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.checkDestroyed, Steps: []resource.TestStep{
				{Config: config, ConfigPlanChecks: emptyPlans()},
				{PreConfig: func() { f.mu.Lock(); defer f.mu.Unlock(); f.remoteChange = field }, Config: config, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
				{ResourceName: profileAddress, ImportState: true, ImportStateVerify: true},
				{Config: strings.ReplaceAll(config, `name = "Disabled"`, `name = "Enabled"`), ConfigPlanChecks: emptyPlans()},
			}})
		})
	}
}

func TestTerraformAccessProfileEmptyAccessBundles(t *testing.T) {
	terraformExecutable(t)
	f := newProfileFixture(t)
	f.omitOptionalSettings, f.emptyBundles = true, true
	config := providerConfig(f.server.URL, false) + fmt.Sprintf(`
resource "serval_access_profile" "test" {
  workspace_id = %q
  name = "Disabled"
  matching_criteria = {}
  access_bundles = { access_bundle_ids = [] }
}
`, profileWorkspaceID)
	resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.checkDestroyed, Steps: []resource.TestStep{{Config: config, ConfigPlanChecks: emptyPlans()}}})
}

func TestTerraformAccessProfileGrantRequiresOneTarget(t *testing.T) {
	for _, targets := range []string{"", `workflow_id = "00000000-0000-4000-8000-000000000510"
  form_id = "00000000-0000-4000-8000-000000000511"`} {
		t.Run(fmt.Sprintf("targets_%d", strings.Count(targets, "_id")), func(t *testing.T) {
			terraformExecutable(t)
			f := newProfileFixture(t)
			config := providerConfig(f.server.URL, false) + fmt.Sprintf(`
resource "serval_access_profile_grant" "test" {
  access_profile_id = %q
  %s
}
`, profileID, targets)
			resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.checkDestroyed, Steps: []resource.TestStep{{Config: config, ExpectError: regexp.MustCompile(`(?i)(exactly one|only one)`)}}})
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.profileCreates != 0 || f.grantCreates != 0 {
				t.Fatal("invalid grant reached the API")
			}
		})
	}
}

func profileConfig(baseURL, stage string, replaceWorkflow bool) string {
	fields := `matching_criteria = {}`
	if stage == "Initial" {
		fields = fmt.Sprintf(`description = "Managed profile"
  matching_criteria = {
    groups = { included_group_ids = [%q, %q] }
    current_workspace = { workspace_roles = ["TEAM_ROLE_BUILDER", "TEAM_ROLE_MANAGER"] }
    attributes = { criteria = [
      { attribute_key = "department", operator = "ACCESS_PROFILE_ATTRIBUTE_OPERATOR_IS_NONE_OF", condition_group = 0, match_values = ["Support", "Contractor"] },
      { attribute_key = "location", operator = "ACCESS_PROFILE_ATTRIBUTE_OPERATOR_IS_EMPTY", condition_group = 0, match_values = [] }
    ] }
  }`, profileGroupTwoID, profileGroupID)
	}
	roles, currentWorkspace, attributeCriteria := "[]", "", "[]"
	if stage == "Enabled" {
		roles = fmt.Sprintf(`[{ app_resource_role_id = %q }]`, profileRoleID)
		currentWorkspace = `current_workspace = { workspace_roles = ["TEAM_ROLE_BUILDER"], custom_roles = { custom_role_ids = [] } }`
		attributeCriteria = `[
        { attribute_key = "department", operator = "ACCESS_PROFILE_ATTRIBUTE_OPERATOR_IS_NONE_OF", condition_group = 0, match_values = ["Support", "Contractor"] },
        { attribute_key = "location", operator = "ACCESS_PROFILE_ATTRIBUTE_OPERATOR_IS_EMPTY", condition_group = 0, match_values = [] }
      ]`
	}
	fields += fmt.Sprintf(`
  birthright = {
    enabled = %t
    unmatch_action = "ACCESS_PROFILE_UNMATCH_ACTION_REVOKE"
    access_bundle_ids = []
    app_resource_roles = %s
    matching_criteria = {
      groups = { match_type = "ACCESS_PROFILE_GROUP_MATCH_TYPE_ANY", included_group_ids = [], excluded_group_ids = [] }
      attributes = { criteria = %s }
      %s
    }
  }`, stage == "Enabled", roles, attributeCriteria, currentWorkspace)
	workflowID := "00000000-0000-4000-8000-000000000510"
	if replaceWorkflow {
		workflowID = "00000000-0000-4000-8000-000000000519"
	}
	return providerConfig(baseURL, false) + fmt.Sprintf(`
resource "serval_access_profile" "test" {
  workspace_id = %q
  name = %q
  %s
}
resource "serval_access_profile_grant" "role" {
  access_profile_id = serval_access_profile.test.id
  app_resource_role_id = %q
}
resource "serval_access_profile_grant" "workflow" {
  access_profile_id = serval_access_profile.test.id
  workflow_id = %q
}
resource "serval_access_profile_grant" "form" {
  access_profile_id = serval_access_profile.test.id
  form_id = "00000000-0000-4000-8000-000000000511"
}
resource "serval_access_profile_grant" "skill" {
  access_profile_id = serval_access_profile.test.id
  skill_id = "00000000-0000-4000-8000-000000000512"
}
`, profileWorkspaceID, stage, fields, profileRoleID, workflowID)
}

type profileFixture struct {
	mu                                                         sync.Mutex
	server                                                     *httptest.Server
	stage                                                      string
	grants                                                     map[string]map[string]any
	grantTargets                                               map[string][]any
	reversed                                                   bool
	omitOptionalSettings                                       bool
	emptyBundles                                               bool
	remoteChange                                               string
	profileCreates, profileUpdates, grantCreates, grantDeletes int
	unexpected                                                 []string
}

func newProfileFixture(t *testing.T) *profileFixture {
	t.Helper()
	f := &profileFixture{grants: map[string]map[string]any{}}
	f.server = httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(f.server.Close)
	return f
}

func (f *profileFixture) serveHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v2/"), "/")
	if !strings.HasPrefix(r.URL.Path, "/v2/") || len(parts) > 2 || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer test-token" {
		f.reject(w, r, "unexpected route, query or auth")
		return
	}
	id := ""
	if len(parts) == 2 {
		id = parts[1]
	}
	if r.Method != http.MethodPost && id == "" {
		f.reject(w, r, "missing resource ID")
		return
	}
	var body map[string]any
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			f.reject(w, r, err.Error())
			return
		}
	}
	var result map[string]any
	switch parts[0] {
	case "access-profiles":
		if id != "" && (id != profileID || f.stage == "") {
			http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
			return
		}
		switch r.Method {
		case http.MethodPost, http.MethodPut:
			stage, _ := body["name"].(string)
			if !slices.Contains([]string{"Initial", "Enabled", "Disabled"}, stage) {
				f.reject(w, r, "unexpected profile name")
				return
			}
			expected := profileWriteFixture(stage)
			if f.omitOptionalSettings {
				delete(expected, "birthright")
				delete(expected, "description")
			}
			if f.emptyBundles {
				expected["accessBundles"] = map[string]any{"accessBundleIds": []any{}}
			}
			if r.Method == http.MethodPost {
				expected["teamId"] = profileWorkspaceID
				if id != "" || f.stage != "" {
					f.reject(w, r, "unexpected profile create")
					return
				}
				f.profileCreates++
			} else {
				expected["replaceMatchingCriteria"] = true
				f.profileUpdates++
			}
			if !reflect.DeepEqual(profileComparable(body), profileComparable(expected)) {
				f.reject(w, r, fmt.Sprintf("body mismatch: got %v; want %v", body, expected))
				return
			}
			f.stage = stage
		case http.MethodDelete:
			if len(f.grants) != 0 {
				f.reject(w, r, "profile deleted before independent grants")
				return
			}
			f.stage = ""
			_ = json.NewEncoder(w).Encode(map[string]any{})
			return
		case http.MethodGet:
		default:
			f.reject(w, r, "unexpected profile method")
			return
		}
		if f.stage == "" {
			http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
			return
		}
		result = profileReadFixture(f.stage)
		if f.omitOptionalSettings {
			result["birthright"] = profileWriteFixture("Disabled")["birthright"]
		}
		if f.remoteChange == "accessBundles" {
			result["accessBundles"] = map[string]any{"accessBundleIds": []any{"00000000-0000-4000-8000-000000000550"}}
		} else if f.remoteChange == "birthright" {
			result["birthright"] = profileWriteFixture("Enabled")["birthright"]
		}
	case "access-profile-grants":
		switch r.Method {
		case http.MethodPost:
			if id != "" || f.stage == "" || body["accessProfileId"] != profileID || len(body) != 2 {
				f.reject(w, r, "unexpected grant body")
				return
			}
			var target string
			for _, key := range []string{"workflowId", "appResourceRoleId", "formId", "skillId"} {
				if body[key] != nil {
					target = key
				}
			}
			expectedTargets := map[string][]any{
				"appResourceRoleId": {profileRoleID},
				"workflowId":        {"00000000-0000-4000-8000-000000000510", "00000000-0000-4000-8000-000000000519"},
				"formId":            {"00000000-0000-4000-8000-000000000511"},
				"skillId":           {"00000000-0000-4000-8000-000000000512"},
			}
			if f.grantTargets != nil {
				expectedTargets = f.grantTargets
			}
			if target == "" || !slices.Contains(expectedTargets[target], body[target]) {
				f.reject(w, r, "unexpected grant target")
				return
			}
			f.grantCreates++
			id = fmt.Sprintf("00000000-0000-4000-8000-%012d", 600+f.grantCreates)
			f.grants[id] = map[string]any{"id": id, "accessProfileId": profileID, target: body[target], "excluded": false, "tracksTeamDefaultAccessProfile": false, "createdAt": "2026-12-05T12:00:00Z"}
		case http.MethodGet:
		case http.MethodDelete:
			if f.grants[id] != nil {
				delete(f.grants, id)
				f.grantDeletes++
			}
			_ = json.NewEncoder(w).Encode(map[string]any{})
			return
		default:
			f.reject(w, r, "grants have no update operation")
			return
		}
		result = f.grants[id]
		if result == nil {
			http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
			return
		}
	default:
		f.reject(w, r, "unexpected resource type")
		return
	}
	if f.reversed {
		result = profileReverse(result).(map[string]any)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": result})
}

func profileWriteFixture(stage string) map[string]any {
	criteria := profileEmptyCriteria()
	birthrightCriteria := profileEmptyCriteria()
	roles := []any{}
	if stage == "Initial" {
		criteria["groups"].(map[string]any)["includedGroupIds"] = []any{profileGroupID, profileGroupTwoID}
		criteria["currentTeam"] = map[string]any{"teamRoles": []any{"TEAM_ROLE_MANAGER", "TEAM_ROLE_BUILDER"}, "customRoles": map[string]any{"customRoleIds": []any{}}}
		criteria["attributes"] = map[string]any{"criteria": []any{
			map[string]any{"attributeKey": "department", "operator": "ACCESS_PROFILE_ATTRIBUTE_OPERATOR_IS_NONE_OF", "conditionGroup": float64(0), "matchValues": []any{"Contractor", "Support"}},
			map[string]any{"attributeKey": "location", "operator": "ACCESS_PROFILE_ATTRIBUTE_OPERATOR_IS_EMPTY", "conditionGroup": float64(0), "matchValues": []any{}},
		}}
	}
	if stage == "Enabled" {
		birthrightCriteria["currentTeam"] = map[string]any{"teamRoles": []any{"TEAM_ROLE_BUILDER"}, "customRoles": map[string]any{"customRoleIds": []any{}}}
		birthrightCriteria["attributes"] = map[string]any{"criteria": []any{
			map[string]any{"attributeKey": "department", "operator": "ACCESS_PROFILE_ATTRIBUTE_OPERATOR_IS_NONE_OF", "conditionGroup": float64(0), "matchValues": []any{"Contractor", "Support"}},
			map[string]any{"attributeKey": "location", "operator": "ACCESS_PROFILE_ATTRIBUTE_OPERATOR_IS_EMPTY", "conditionGroup": float64(0), "matchValues": []any{}},
		}}
		roles = []any{map[string]any{"appResourceRoleId": profileRoleID}}
	}
	result := map[string]any{"name": stage, "matchingCriteria": criteria, "birthright": map[string]any{"enabled": stage == "Enabled", "unmatchAction": "ACCESS_PROFILE_UNMATCH_ACTION_REVOKE", "accessBundleIds": []any{}, "appResourceRoles": roles, "matchingCriteria": birthrightCriteria}}
	if stage == "Initial" {
		result["description"] = "Managed profile"
	} else if stage == "Enabled" {
		result["description"] = ""
	}
	return result
}

// Owning-service serializers add the exclusion flag and omit cleared descriptions;
// neither derived field is part of the managed write contract.
func profileReadFixture(stage string) map[string]any {
	result := profileWriteFixture(stage)
	result["id"], result["teamId"], result["scopedId"] = profileID, profileWorkspaceID, "apr_abcdefghijklmnopqrstuv"
	result["createdAt"], result["isTeamDefault"] = "2026-12-05T12:00:00Z", false
	result["accessBundles"] = map[string]any{"accessBundleIds": []any{}}
	result["grants"] = map[string]any{"workflows": []any{map[string]any{"workflowId": "00000000-0000-4000-8000-000000000599"}}}
	if stage != "Initial" {
		delete(result, "description")
	} else {
		criteria := result["matchingCriteria"].(map[string]any)["attributes"].(map[string]any)["criteria"].([]any)
		criteria[0].(map[string]any)["isExcluded"] = true
		criteria[1].(map[string]any)["isExcluded"] = false
	}
	if stage == "Enabled" {
		criteria := result["birthright"].(map[string]any)["matchingCriteria"].(map[string]any)["attributes"].(map[string]any)["criteria"].([]any)
		criteria[0].(map[string]any)["isExcluded"] = true
		criteria[1].(map[string]any)["isExcluded"] = false
	}
	return result
}

func profileEmptyCriteria() map[string]any {
	return map[string]any{"groups": map[string]any{"matchType": "ACCESS_PROFILE_GROUP_MATCH_TYPE_ANY", "includedGroupIds": []any{}, "excludedGroupIds": []any{}}, "attributes": map[string]any{"criteria": []any{}}}
}

func profileComparable(value any) any {
	switch value := value.(type) {
	case map[string]any:
		result := map[string]any{}
		for key, item := range value {
			if item != nil {
				result[key] = profileComparable(item)
			}
		}
		return result
	case []any:
		result := make([]any, len(value))
		for i, item := range value {
			result[i] = profileComparable(item)
		}
		slices.SortFunc(result, func(a, b any) int {
			first, _ := json.Marshal(a)
			second, _ := json.Marshal(b)
			return strings.Compare(string(first), string(second))
		})
		return result
	default:
		return value
	}
}

func profileReverse(value any) any {
	switch value := value.(type) {
	case map[string]any:
		result := map[string]any{}
		for key, item := range value {
			result[key] = profileReverse(item)
		}
		return result
	case []any:
		result := make([]any, len(value))
		for i, item := range value {
			result[len(value)-i-1] = profileReverse(item)
		}
		return result
	default:
		return value
	}
}

func (f *profileFixture) reverseCollections() { f.mu.Lock(); defer f.mu.Unlock(); f.reversed = true }
func (f *profileFixture) reject(w http.ResponseWriter, r *http.Request, reason string) {
	f.unexpected = append(f.unexpected, r.Method+" "+r.URL.String()+": "+reason)
	http.Error(w, `{"message":"unexpected request"}`, http.StatusBadRequest)
}
func (f *profileFixture) checkDestroyed(*terraform.State) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.unexpected) > 0 {
		return fmt.Errorf("unexpected requests: %v", f.unexpected)
	}
	if f.stage != "" || len(f.grants) != 0 {
		return fmt.Errorf("profile or grants remain after destroy")
	}
	return nil
}
