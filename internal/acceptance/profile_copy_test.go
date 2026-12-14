package acceptance_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestTerraformAccessProfileDataSourceCopy(t *testing.T) {
	terraformExecutable(t)
	const sourceID = "00000000-0000-4000-8000-000000000580"
	const customRoleID = "00000000-0000-4000-8000-000000000581"
	const bundleID = "00000000-0000-4000-8000-000000000582"
	criteria := func(role string) map[string]any {
		return map[string]any{
			"currentTeam": map[string]any{"teamRoles": []any{role}, "customRoles": map[string]any{"customRoleIds": []any{customRoleID}}},
			"groups":      map[string]any{"matchType": "ACCESS_PROFILE_GROUP_MATCH_TYPE_ALL", "includedGroupIds": []any{profileGroupID}, "excludedGroupIds": []any{profileGroupTwoID}},
			"attributes": map[string]any{"criteria": []any{map[string]any{
				"attributeKey": "department", "operator": "ACCESS_PROFILE_ATTRIBUTE_OPERATOR_IS_NONE_OF", "conditionGroup": float64(1), "matchValues": []any{"Contractor", "Support"},
			}}},
		}
	}
	writeProfile := func() map[string]any {
		return map[string]any{
			"name": "Copied profile", "teamId": profileWorkspaceID,
			"matchingCriteria": criteria("TEAM_ROLE_VIEWER"),
			"birthright": map[string]any{
				"enabled": false, "unmatchAction": "ACCESS_PROFILE_UNMATCH_ACTION_KEEP", "accessBundleIds": []any{bundleID},
				"appResourceRoles": []any{map[string]any{"appResourceRoleId": profileRoleID}},
				"matchingCriteria": criteria("TEAM_ROLE_BUILDER"),
			},
		}
	}
	expected := writeProfile()
	targetName := "Copied profile"
	readProfile := func(id string) map[string]any {
		// Add the response-only fields to exercise Terraform's intentional
		// removal of derived fields alongside its list-to-set conversion.
		result := writeProfile()
		result["id"], result["scopedId"] = id, "apr_abcdefghijklmnopqrstuv"
		result["createdAt"], result["isTeamDefault"] = "2026-12-05T12:00:00Z", false
		result["accessBundles"] = map[string]any{"accessBundleIds": []any{}}
		birthright := result["birthright"].(map[string]any)
		lossPercent := 65
		if id == profileID {
			result["name"] = targetName
			lossPercent = 20
		}
		birthright["removalFailsafe"] = map[string]any{"maxLossPercent": lossPercent}
		birthright["appResourceRoles"].([]any)[0].(map[string]any)["useTeamDefaultAccessProfile"] = false
		for _, matching := range []any{result["matchingCriteria"], birthright["matchingCriteria"]} {
			matching.(map[string]any)["attributes"].(map[string]any)["criteria"].([]any)[0].(map[string]any)["isExcluded"] = true
		}
		return result
	}
	var mu sync.Mutex
	var exists bool
	var creates, updates, deletes, sourceReads int
	var unexpected []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		reject := func(reason string) {
			unexpected = append(unexpected, r.Method+" "+r.URL.String()+": "+reason)
			http.Error(w, `{"message":"unexpected request"}`, http.StatusBadRequest)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" || r.URL.RawQuery != "" {
			reject("unexpected auth or query")
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/access-profiles/"+sourceID:
			sourceReads++
			_ = json.NewEncoder(w).Encode(map[string]any{"data": readProfile(sourceID)})
			return
		case r.Method == http.MethodPost && r.URL.Path == "/v2/access-profiles" && !exists:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				reject(err.Error())
				return
			}
			if !reflect.DeepEqual(profileComparable(body), profileComparable(expected)) {
				reject(fmt.Sprintf("copied fields changed: got %v; want %v", body, expected))
				return
			}
			creates++
			exists = true
		case r.Method == http.MethodPut && r.URL.Path == "/v2/access-profiles/"+profileID && exists:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				reject(err.Error())
				return
			}
			want := writeProfile()
			delete(want, "teamId")
			want["name"], want["replaceMatchingCriteria"] = "Updated copied profile", true
			if !reflect.DeepEqual(profileComparable(body), profileComparable(want)) {
				reject(fmt.Sprintf("copied update fields changed: got %v; want %v", body, want))
				return
			}
			targetName = "Updated copied profile"
			updates++
		case r.Method == http.MethodGet && r.URL.Path == "/v2/access-profiles/"+profileID:
			if !exists {
				http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
				return
			}
		case r.Method == http.MethodDelete && r.URL.Path == "/v2/access-profiles/"+profileID && exists:
			exists = false
			deletes++
			_ = json.NewEncoder(w).Encode(map[string]any{})
			return
		default:
			reject("unexpected mutation or route")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": readProfile(profileID)})
	}))
	t.Cleanup(server.Close)
	config := providerConfig(server.URL, false) + fmt.Sprintf(`
data "serval_access_profile" "source" { id = %q }
resource "serval_access_profile" "test" {
  workspace_id = %q
  name = "Copied profile"
  matching_criteria = data.serval_access_profile.source.matching_criteria
  birthright = data.serval_access_profile.source.birthright
}
`, sourceID, profileWorkspaceID)
	stringsSet := func(values ...string) knownvalue.Check {
		checks := make([]knownvalue.Check, len(values))
		for i, value := range values {
			checks[i] = knownvalue.StringExact(value)
		}
		return knownvalue.SetExact(checks)
	}
	criteriaCheck := func(role string) knownvalue.Check {
		return knownvalue.ObjectExact(map[string]knownvalue.Check{
			"current_workspace": knownvalue.ObjectExact(map[string]knownvalue.Check{
				"workspace_roles": stringsSet(role),
				"custom_roles":    knownvalue.ObjectExact(map[string]knownvalue.Check{"custom_role_ids": stringsSet(customRoleID)}),
			}),
			"groups": knownvalue.ObjectExact(map[string]knownvalue.Check{
				"match_type":         knownvalue.StringExact("ACCESS_PROFILE_GROUP_MATCH_TYPE_ALL"),
				"included_group_ids": stringsSet(profileGroupID), "excluded_group_ids": stringsSet(profileGroupTwoID),
			}),
			"attributes": knownvalue.ObjectExact(map[string]knownvalue.Check{"criteria": knownvalue.SetExact([]knownvalue.Check{
				knownvalue.ObjectExact(map[string]knownvalue.Check{
					"attribute_key": knownvalue.StringExact("department"), "operator": knownvalue.StringExact("ACCESS_PROFILE_ATTRIBUTE_OPERATOR_IS_NONE_OF"),
					"condition_group": knownvalue.Int64Exact(1), "match_values": stringsSet("Contractor", "Support"),
				}),
			})}),
		})
	}
	planChecks := []plancheck.PlanCheck{
		plancheck.ExpectKnownValue(profileAddress, tfjsonpath.New("matching_criteria"), criteriaCheck("TEAM_ROLE_VIEWER")),
		plancheck.ExpectKnownValue(profileAddress, tfjsonpath.New("birthright"), knownvalue.ObjectExact(map[string]knownvalue.Check{
			"enabled": knownvalue.Bool(false), "unmatch_action": knownvalue.StringExact("ACCESS_PROFILE_UNMATCH_ACTION_KEEP"),
			"access_bundle_ids": stringsSet(bundleID), "matching_criteria": criteriaCheck("TEAM_ROLE_BUILDER"),
			"app_resource_roles": knownvalue.SetExact([]knownvalue.Check{
				knownvalue.ObjectExact(map[string]knownvalue.Check{"app_resource_role_id": knownvalue.StringExact(profileRoleID)}),
			}),
		})),
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			mu.Lock()
			defer mu.Unlock()
			if exists || creates != 1 || updates != 1 || deletes != 1 || sourceReads == 0 || len(unexpected) != 0 {
				return fmt.Errorf("copy fixture: exists=%t creates=%d updates=%d deletes=%d source reads=%d unexpected=%v", exists, creates, updates, deletes, sourceReads, unexpected)
			}
			return nil
		},
		Steps: []resource.TestStep{{
			Config: config,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("data.serval_access_profile.source", "birthright.removal_failsafe.max_loss_percent", "65"),
				resource.TestCheckNoResourceAttr(profileAddress, "birthright.removal_failsafe.max_loss_percent"),
			),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply:             planChecks,
				PostApplyPreRefresh:  append([]plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}, planChecks...),
				PostApplyPostRefresh: append([]plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}, planChecks...),
			},
		}, {
			Config: strings.ReplaceAll(config, "Copied profile", "Updated copied profile"),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply:             planChecks,
				PostApplyPreRefresh:  append([]plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}, planChecks...),
				PostApplyPostRefresh: append([]plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}, planChecks...),
			},
		}},
	})
}
