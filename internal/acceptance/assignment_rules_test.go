package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const assignmentRuleAddress = "serval_assignment_rule.test"

func TestTerraformAssignmentRuleLifecycle(t *testing.T) {
	terraformExecutable(t)
	var mu sync.Mutex
	rules := map[string]map[string]any{}
	sequence := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v2/auth/token" {
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "test-token", "token_type": "Bearer", "expires_in": 3600})
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		const prefix = "/v2/teams/workspace-1/assignment-rules"
		if r.URL.Path != prefix && !strings.HasPrefix(r.URL.Path, prefix+"/") {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, prefix+"/")
		if r.URL.Path == prefix && r.Method == http.MethodGet {
			items := []map[string]any{}
			for _, rule := range rules {
				items = append(items, rule)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"rules": items, "fallback": []any{}}})
			return
		}
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			var input map[string]any
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			for key := range input {
				if key != "conditions" && key != "actions" {
					t.Errorf("unexpected managed field %s", key)
				}
			}
			if r.Method == http.MethodPost {
				if r.URL.Path != prefix {
					t.Errorf("unexpected POST %s", r.URL.Path)
					w.WriteHeader(400)
					return
				}
				sequence++
				id = fmt.Sprintf("rule-%d", sequence)
				input["id"] = id
				input["displayOrder"] = sequence - 1
				input["createdAt"] = "2026-12-10T10:00:00Z"
				input["updatedAt"] = "2026-12-10T10:00:00Z"
				rules[id] = input
			} else {
				if rules[id] == nil {
					w.WriteHeader(404)
					return
				}
				rules[id]["conditions"] = input["conditions"]
				rules[id]["actions"] = input["actions"]
			}
		} else if rules[id] == nil {
			w.WriteHeader(404)
			return
		}
		if r.Method == http.MethodDelete {
			delete(rules, id)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": rules[id]})
	}))
	t.Cleanup(server.Close)
	client, err := apiclient.New(apiclient.Config{BaseURL: server.URL, ClientID: "test-client", ClientSecret: "test-secret"})
	if err != nil {
		t.Fatal(err)
	}
	runAssignmentRuleLifecycle(t, client, providerConfig(server.URL, true), "workspace-1", "user-1", true)
	mu.Lock()
	defer mu.Unlock()
	if len(rules) != 0 {
		t.Fatalf("leaked test rules: %v", rules)
	}
}

func TestAccLiveAssignmentRuleLifecycle(t *testing.T) {
	if os.Getenv("SERVAL_TEST_LIVE") != "1" || os.Getenv("TF_ACC") != "1" {
		t.Skip("requires SERVAL_TEST_LIVE=1 and TF_ACC=1")
	}
	terraformExecutable(t)
	baseURL := requiredLiveEnv(t, "SERVAL_TEST_BASE_URL")
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme != "https" || !strings.HasSuffix(u.Hostname(), ".devcloud.servaldev.com") {
		t.Fatal("explicit HTTPS dev-cloud URL required")
	}
	config := apiclient.Config{BaseURL: baseURL, ClientID: requiredLiveEnv(t, "SERVAL_TEST_CLIENT_ID"), ClientSecret: requiredLiveEnv(t, "SERVAL_TEST_CLIENT_SECRET")}
	client, err := apiclient.New(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SERVAL_BASE_URL", baseURL)
	t.Setenv("SERVAL_BEARER_TOKEN", "")
	t.Setenv("SERVAL_CLIENT_ID", config.ClientID)
	t.Setenv("SERVAL_CLIENT_SECRET", config.ClientSecret)
	provider := `terraform {
  required_providers {
    serval = { source = "ServalHQ/serval" }
  }
}
provider "serval" {}`
	runAssignmentRuleLifecycle(t, client, provider, requiredLiveEnv(t, "SERVAL_TEST_WORKSPACE_ID"), requiredLiveEnv(t, "SERVAL_TEST_USER_ID"), false)
}

func runAssignmentRuleLifecycle(t *testing.T, client *apiclient.Client, provider, workspace, user string, unit bool) {
	t.Helper()
	ctx := context.Background()
	payload := func(priority string) *bytes.Reader {
		conditions := []any{}
		if priority != "" {
			conditions = append(conditions, map[string]any{"conditions": []any{map[string]any{"ticketPriority": map[string]any{"operator": "RULE_CONDITION_OPERATOR_IN", "priorities": []string{priority}}}}})
		}
		body, err := json.Marshal(map[string]any{"conditions": conditions, "actions": []any{map[string]any{"assignedEntityId": user, "assignedEntityType": "ASSIGNED_ENTITY_TYPE_USER"}}})
		if err != nil {
			t.Fatal(err)
		}
		return bytes.NewReader(body)
	}
	read := func(id string) (map[string]any, error) {
		response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetAssignmentRule(ctx, workspace, id)
		if err != nil {
			return nil, err
		}
		defer response.Body.Close()
		if response.StatusCode != 200 {
			return nil, fmt.Errorf("read rule HTTP %d", response.StatusCode)
		}
		var body struct {
			Data map[string]any `json:"data"`
		}
		err = json.NewDecoder(response.Body).Decode(&body)
		return body.Data, err
	}
	response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateAssignmentRuleWithBody(ctx, workspace, "application/json", payload("low"))
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 200 {
		checkLiveMutation(t, response, nil)
		return
	}
	var created struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	err = json.NewDecoder(response.Body).Decode(&created)
	response.Body.Close()
	if err != nil || created.Data.ID == "" {
		t.Fatalf("unrelated fixture create: %v", err)
	}
	neighbor := created.Data.ID
	var managed string
	cleanup := func(id string) {
		if id != "" {
			res, e := client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteAssignmentRule(ctx, workspace, id)
			if e != nil {
				t.Error(e)
			} else {
				res.Body.Close()
				if res.StatusCode != 200 && res.StatusCode != 404 {
					t.Errorf("cleanup HTTP %d", res.StatusCode)
				}
			}
		}
	}
	t.Cleanup(func() { cleanup(managed); cleanup(neighbor) })
	original, err := read(neighbor)
	if err != nil {
		t.Fatal(err)
	}
	unchanged := func() error {
		current, e := read(neighbor)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(current, original) {
			return fmt.Errorf("unrelated rule or its order changed")
		}
		return nil
	}
	conditions := func(priority string) string {
		if priority == "" {
			return "[]"
		}
		return fmt.Sprintf(`[{ conditions = [{ ticket_priority = { operator = "RULE_CONDITION_OPERATOR_IN", priorities = [%q] } }] }]`, priority)
	}
	config := func(priority string) string {
		return provider + fmt.Sprintf(`
resource "serval_assignment_rule" "test" {
  workspace_id = %q
  conditions = %s
  actions = [{ assigned_entity_id = %q, assigned_entity_type = "ASSIGNED_ENTITY_TYPE_USER" }]
}
data "serval_assignment_rule" "test" {
  workspace_id = serval_assignment_rule.test.workspace_id
  id = serval_assignment_rule.test.id
}
data "serval_assignment_rules" "test" {
  workspace_id = serval_assignment_rule.test.workspace_id
  depends_on = [serval_assignment_rule.test]
}
`, workspace, conditions(priority), user)
	}
	initial, updated, cleared := config("urgent"), config("high"), config("")
	var order string
	check := func(state *terraform.State) error {
		r := state.RootModule().Resources[assignmentRuleAddress]
		if r == nil || r.Primary.ID == "" {
			return fmt.Errorf("missing managed rule")
		}
		if managed == "" {
			managed = r.Primary.ID
			order = r.Primary.Attributes["display_order"]
		} else if managed != r.Primary.ID || order != r.Primary.Attributes["display_order"] {
			return fmt.Errorf("content edit changed identity or precedence")
		}
		if r.Primary.Attributes["workspace_id"] != workspace {
			return fmt.Errorf("lost workspace scope")
		}
		return unchanged()
	}
	importID := func(*terraform.State) (string, error) {
		return url.PathEscape(workspace) + "/" + url.PathEscape(managed), nil
	}
	resource.Test(t, resource.TestCase{IsUnitTest: unit, ProtoV6ProviderFactories: factories(), CheckDestroy: func(*terraform.State) error {
		res, e := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetAssignmentRule(ctx, workspace, managed)
		if e != nil {
			return e
		}
		res.Body.Close()
		if res.StatusCode != 404 {
			return fmt.Errorf("managed rule survived destroy: HTTP %d", res.StatusCode)
		}
		return unchanged()
	}, Steps: []resource.TestStep{
		{Config: initial, Check: resource.ComposeTestCheckFunc(check, resource.TestCheckResourceAttr("data.serval_assignment_rule.test", "workspace_id", workspace), resource.TestCheckResourceAttr("data.serval_assignment_rules.test", "items.#", "2")), ConfigPlanChecks: emptyPlans()},
		{ResourceName: assignmentRuleAddress, ImportState: true, ImportStateIdFunc: importID, ImportStateVerify: true},
		{ResourceName: assignmentRuleAddress, ImportState: true, ImportStateIdFunc: importID, ImportStateKind: resource.ImportBlockWithID},
		{Config: initial, PlanOnly: true, ConfigPlanChecks: emptyPlans()},
		{Config: updated, Check: check, ConfigPlanChecks: emptyPlans()},
		{Config: cleared, Check: resource.ComposeTestCheckFunc(check, resource.TestCheckResourceAttr(assignmentRuleAddress, "conditions.#", "0")), ConfigPlanChecks: emptyPlans()},
		{PreConfig: func() {
			res, e := client.PAPI.SvrelayPublicv2PublicAPIServiceV2UpdateAssignmentRuleWithBody(ctx, workspace, managed, "application/json", payload("urgent"))
			checkLiveMutation(t, res, e)
		}, Config: cleared, Check: check, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(assignmentRuleAddress, plancheck.ResourceActionUpdate)}, PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
	}})
	// Delete the fixture after verifying Terraform did not touch it.
	cleanup(neighbor)
}
