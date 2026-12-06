package acceptance_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func TestTerraformLegacyApprovalCompatibility(t *testing.T) {
	terraformExecutable(t)
	for _, kind := range []struct{ name, route, attr, apiAttr string }{
		{"workflow_approval_procedure", "workflows", "workflow_id", "workflowId"},
		{"access_policy_approval_procedure", "access-policies", "access_policy_id", "accessPolicyId"},
	} {
		t.Run(kind.name, func(t *testing.T) {
			var mu sync.Mutex
			objects := map[string]map[string]any{}
			creates, deletes := 0, 0
			basePath := "/v2/" + kind.route + "/parent/approval-procedures"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				if !strings.HasPrefix(r.URL.Path, basePath) {
					t.Errorf("unexpected path: %s", r.URL.Path)
					http.Error(w, "bad path", 400)
					return
				}
				id := strings.TrimPrefix(r.URL.Path, basePath+"/")
				switch r.Method {
				case http.MethodPost:
					if r.URL.Path != basePath {
						t.Errorf("unexpected POST: %s", r.URL.Path)
						http.Error(w, "bad path", 400)
						return
					}
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Error(err)
						http.Error(w, "bad body", 400)
						return
					}
					creates++
					id = fmt.Sprintf("procedure-%d", creates)
					steps := body["steps"].([]any)
					for i, step := range steps {
						step.(map[string]any)["id"] = fmt.Sprintf("%s-step-%d", id, i)
					}
					objects[id] = map[string]any{"id": id, kind.apiAttr: "parent", "steps": steps}
				case http.MethodGet:
					if objects[id] == nil {
						http.Error(w, "not found", 404)
						return
					}
				case http.MethodDelete:
					delete(objects, id)
					deletes++
					json.NewEncoder(w).Encode(map[string]any{})
					return
				default:
					t.Errorf("unexpected method: %s", r.Method)
					http.Error(w, "bad method", 400)
					return
				}
				json.NewEncoder(w).Encode(map[string]any{"data": objects[id]})
			}))
			defer server.Close()
			config := func(n int) string {
				steps := []string{}
				for i := 0; i < n; i++ {
					steps = append(steps, fmt.Sprintf(`{allow_self_approval=false,approvers=[{user={user_id="user-%d"},notify=true}]}`, i))
				}
				return providerConfig(server.URL, false) + fmt.Sprintf("\nresource \"serval_%s\" \"test\" {\n %s=\"parent\"\n steps=[%s]\n}\n", kind.name, kind.attr, strings.Join(steps, ","))
			}
			address := "serval_" + kind.name + ".test"
			steps := []resource.TestStep{{Config: config(0), ConfigPlanChecks: emptyPlans()}}
			for _, n := range []int{1, 2, 1, 0} {
				check := resource.TestCheckResourceAttr(address, "steps.#", fmt.Sprint(n))
				if n > 0 {
					check = resource.ComposeTestCheckFunc(check, resource.TestCheckResourceAttrSet(address, "steps.0.id"))
				}
				steps = append(steps, resource.TestStep{Config: config(n), Check: check, ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionReplace)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				}})
			}
			resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), Steps: steps})
			mu.Lock()
			defer mu.Unlock()
			if creates != 5 || deletes != 5 || len(objects) != 0 {
				t.Fatalf("unexpected creates=%d deletes=%d objects=%d", creates, deletes, len(objects))
			}
		})
	}
}
