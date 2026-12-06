package acceptance_test

import (
	"encoding/json"
	"fmt"
	"maps"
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

const approvalAddress = "serval_approval_procedure.test"
const approvalWorkflowID = "00000000-0000-4000-8000-000000000301"

func TestTerraformApprovalProcedureLifecycle(t *testing.T) {
	terraformExecutable(t)
	f := newApprovalFixture(t)
	initial := approvalConfig(f.server.URL, "Initial", `
  description = "Managed approvals"
  steps = [{
    rule = "APPROVAL_PROCEDURE_STEP_RULE_ANY"
    approvers = [{ notify = true, group = { group_id = "00000000-0000-4000-8000-000000000302", min_approvals = 2 } }]
    fallback = {
      escalate_after_seconds = 300
      step = {
        rule = "APPROVAL_PROCEDURE_STEP_RULE_ANY"
        approvers = [{ notify = true, user = { user_id = "00000000-0000-4000-8000-000000000303" } }]
      }
    }
  }]
`)
	updated := approvalConfig(f.server.URL, "Multiple approvers", `
  timeout_seconds = 7200
  steps = [{
    rule = "APPROVAL_PROCEDURE_STEP_RULE_ALL"
    allow_self_approval = false
    auto_approve_self = false
    approver_justification_mode = "APPROVER_JUSTIFICATION_MODE_REQUIRED"
    mask_approvers = true
    masked_approver_alias = "Security team"
    approvers = [
      { notify = true, group = { group_id = "00000000-0000-4000-8000-000000000302", min_approvals = 3 } },
      { notify = true, user = { user_id = "00000000-0000-4000-8000-000000000303" } },
      { notify = true, manager = {} },
    ]
    custom_workflow = { workflow_id = data.serval_workflow.approver.id }
  }]
`)
	workflowOnly := approvalConfig(f.server.URL, "Workflow approver", `
  steps = [{
    rule = "APPROVAL_PROCEDURE_STEP_RULE_ANY"
    custom_workflow = { workflow_id = data.serval_workflow.approver.id }
  }]
`)
	var id string
	sameID := func(state *terraform.State) error {
		if got := state.RootModule().Resources[approvalAddress].Primary.ID; got != id {
			return fmt.Errorf("approval procedure identity changed: %s -> %s", id, got)
		}
		return nil
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: initial, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
				func(state *terraform.State) error {
					id = state.RootModule().Resources[approvalAddress].Primary.ID
					return nil
				},
				resource.TestCheckResourceAttrSet(approvalAddress, "scoped_id"),
				resource.TestCheckResourceAttr(approvalAddress, "timeout_seconds", "2592000"),
				resource.TestCheckResourceAttr(approvalAddress, "steps.0.allow_self_approval", "true"),
				resource.TestCheckResourceAttr(approvalAddress, "steps.0.approver_justification_mode", "APPROVER_JUSTIFICATION_MODE_NOT_REQUESTED"),
				resource.TestCheckTypeSetElemNestedAttrs(approvalAddress, "steps.0.approvers.*", map[string]string{"group.group_id": "00000000-0000-4000-8000-000000000302", "group.min_approvals": "2"}),
				resource.TestCheckTypeSetElemNestedAttrs(approvalAddress, "steps.0.fallback.step.approvers.*", map[string]string{"user.user_id": "00000000-0000-4000-8000-000000000303"}),
			)},
			{ResourceName: approvalAddress, ImportState: true, ImportStateVerify: true},
			{ResourceName: approvalAddress, ImportState: true, ImportStateKind: resource.ImportBlockWithID},
			{Config: updated, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(sameID,
				resource.TestCheckResourceAttr(approvalAddress, "description", ""),
				resource.TestCheckResourceAttr(approvalAddress, "steps.0.approvers.#", "3"),
				resource.TestCheckResourceAttr(approvalAddress, "steps.0.custom_workflow.workflow_id", approvalWorkflowID),
				resource.TestCheckNoResourceAttr(approvalAddress, "steps.0.fallback.escalate_after_seconds"),
				resource.TestCheckResourceAttr(approvalAddress, "steps.0.masked_approver_alias", "Security team"),
			)},
			{Config: updated, PlanOnly: true},
			{Config: workflowOnly, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(sameID,
				resource.TestCheckResourceAttr(approvalAddress, "steps.0.approvers.#", "0"),
				resource.TestCheckResourceAttr(approvalAddress, "steps.0.allow_self_approval", "true"),
				resource.TestCheckResourceAttr(approvalAddress, "steps.0.auto_approve_self", "true"),
				resource.TestCheckResourceAttr(approvalAddress, "steps.0.mask_approvers", "false"),
				resource.TestCheckNoResourceAttr(approvalAddress, "steps.0.masked_approver_alias"),
			)},
			{PreConfig: func() { f.changeName(id) }, Config: workflowOnly, Check: sameID, ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(approvalAddress, plancheck.ResourceActionUpdate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			}},
		},
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.creates != 1 || f.updates != 3 || f.deletes != 1 || f.workflowReads == 0 {
		t.Fatalf("unexpected requests: creates=%d updates=%d deletes=%d workflow reads=%d", f.creates, f.updates, f.deletes, f.workflowReads)
	}
	if len(f.unexpected) > 0 {
		t.Fatal(f.unexpected)
	}
}

func TestTerraformApprovalProcedureMixedNotifyDefaults(t *testing.T) {
	terraformExecutable(t)
	f := newApprovalFixture(t)
	config := func(groupNotify, userNotify string) string {
		return approvalConfig(f.server.URL, "Mixed notification settings", fmt.Sprintf(`
  steps = [{
    rule = "APPROVAL_PROCEDURE_STEP_RULE_ALL"
    allow_self_approval = false
    approvers = [
      { %s group = { group_id = "00000000-0000-4000-8000-000000000302" } },
      { %s user = { user_id = "00000000-0000-4000-8000-000000000303" } },
    ]
  }]
`, groupNotify, userNotify))
	}
	initial, updated := config("notify = true,", ""), config("", "notify = true,")
	check := func(groupNotify, userNotify string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(approvalAddress, "steps.0.allow_self_approval", "false"),
			resource.TestCheckTypeSetElemNestedAttrs(approvalAddress, "steps.0.approvers.*", map[string]string{"group.group_id": "00000000-0000-4000-8000-000000000302", "notify": groupNotify}),
			resource.TestCheckTypeSetElemNestedAttrs(approvalAddress, "steps.0.approvers.*", map[string]string{"user.user_id": "00000000-0000-4000-8000-000000000303", "notify": userNotify}),
		)
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: initial, ConfigPlanChecks: emptyPlans(), Check: check("true", "false")},
			{Config: initial, PlanOnly: true},
			{Config: updated, ConfigPlanChecks: emptyPlans(), Check: check("false", "true")},
			{Config: updated, PlanOnly: true},
		},
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.creates != 1 || f.updates != 1 || f.deletes != 1 {
		t.Fatalf("mixed defaults caused unexpected mutations: creates=%d updates=%d deletes=%d", f.creates, f.updates, f.deletes)
	}
}

func TestTerraformApprovalProcedureNestedFallbackExcluded(t *testing.T) {
	terraformExecutable(t)
	f := newApprovalFixture(t)
	config := approvalConfig(f.server.URL, "Excluded recursion", `
  steps = [{
    rule = "APPROVAL_PROCEDURE_STEP_RULE_ANY"
    approvers = [{ notify = true, manager = {} }]
    fallback = {
      escalate_after_seconds = 300
      step = {
        rule = "APPROVAL_PROCEDURE_STEP_RULE_ANY"
        approvers = [{ notify = true, manager = {} }]
        fallback = { escalate_after_seconds = 600, step = {} }
      }
    }
  }]
`)
	// Terraform discards extra object keys before provider validation. Exclusion
	// removes this unsupported field from state and requests, but cannot reject it.
	resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.checkDestroyed,
		Steps: []resource.TestStep{{Config: config, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
			resource.TestCheckNoResourceAttr(approvalAddress, "steps.0.fallback.step.fallback"),
			func(state *terraform.State) error {
				f.mu.Lock()
				defer f.mu.Unlock()
				id := state.RootModule().Resources[approvalAddress].Primary.ID
				step := f.objects[id]["steps"].([]any)[0].(map[string]any)["fallback"].(map[string]any)["step"].(map[string]any)
				if _, exists := step["fallback"]; exists {
					return fmt.Errorf("excluded recursive fallback reached API")
				}
				return nil
			},
		)}},
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.creates != 1 || f.updates != 0 {
		t.Fatal("unexpected mutations for the supported single-fallback shape")
	}
}

func TestTerraformApprovalProcedureCanonicalInputs(t *testing.T) {
	terraformExecutable(t)
	for _, test := range []struct{ name, step string }{
		{"explicit rule", `approvers = [{notify=true, manager={}}]`},
		{"canonical justification", `rule="APPROVAL_PROCEDURE_STEP_RULE_ANY", approver_justification_mode="APPROVER_JUSTIFICATION_MODE_UNSPECIFIED", approvers=[{notify=true,manager={}}]`},
		{"canonical group minimum", `rule="APPROVAL_PROCEDURE_STEP_RULE_ANY", approvers=[{notify=true,group={group_id="00000000-0000-4000-8000-000000000302",min_approvals=1}}]`},
		{"one approver source", `rule="APPROVAL_PROCEDURE_STEP_RULE_ANY", approvers=[{notify=true,manager={},user={user_id="00000000-0000-4000-8000-000000000303"}}]`},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newApprovalFixture(t)
			resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.checkDestroyed,
				Steps: []resource.TestStep{{Config: approvalConfig(f.server.URL, "Invalid contract", "steps=[{"+test.step+"}]"), ExpectError: regexp.MustCompile(`(?is)(invalid|missing|must|at least|required|requires|one of)`)}}})
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.creates != 0 || f.updates != 0 {
				t.Fatal("invalid canonical input reached the API")
			}
		})
	}
}

func approvalConfig(baseURL, name, fields string) string {
	return providerConfig(baseURL, false) + fmt.Sprintf(`
data "serval_workflow" "approver" { id = %q }
resource "serval_approval_procedure" "test" {
  workspace_id = "00000000-0000-4000-8000-000000000300"
  name = %q
  %s
}
`, approvalWorkflowID, name, fields)
}

type approvalFixture struct {
	mu                                              sync.Mutex
	server                                          *httptest.Server
	objects                                         map[string]map[string]any
	creates, updates, deletes, workflowReads, reads int
	unexpected                                      []string
}

func newApprovalFixture(t *testing.T) *approvalFixture {
	t.Helper()
	f := &approvalFixture{objects: map[string]map[string]any{}}
	f.server = httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(f.server.Close)
	return f
}

func (f *approvalFixture) serveHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.Header.Get("Authorization") != "Bearer test-token" {
		f.reject(w, r, "unexpected authorization")
		return
	}
	if r.URL.Path == "/v2/workflows/"+approvalWorkflowID && r.Method == http.MethodGet && r.URL.Query().Encode() == "includePublished=true" {
		f.workflowReads++
		workflow := map[string]any{"id": approvalWorkflowID, "teamId": "00000000-0000-4000-8000-000000000300", "scopedId": "wf_fixture", "name": "Approval workflow", "description": "Approval logic", "content": "workflow content", "isEnabled": true}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": workflow, "publishedConfiguration": map[string]any{"data": workflow}})
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v2/"), "/")
	if len(parts) > 2 || parts[0] != "approval-procedures" || r.URL.RawQuery != "" {
		f.reject(w, r, "unexpected route")
		return
	}
	id := ""
	if len(parts) == 2 {
		id = parts[1]
	}
	object := f.objects[id]
	switch r.Method {
	case http.MethodPost, http.MethodPut:
		if r.Method == http.MethodPut && object == nil {
			http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			f.reject(w, r, err.Error())
			return
		}
		for name := range body {
			if !slices.Contains([]string{"name", "description", "timeoutSeconds", "steps", "teamId", "scopedId"}, name) {
				f.reject(w, r, "unexpected body field "+name)
				return
			}
		}
		steps, ok := body["steps"].([]any)
		if !ok || len(steps) == 0 {
			f.reject(w, r, "missing steps")
			return
		}
		if r.Method == http.MethodPost {
			if id != "" {
				f.reject(w, r, "create path includes ID")
				return
			}
			f.creates++
			id = fmt.Sprintf("00000000-0000-4000-8000-%012d", 400+f.creates)
			object = map[string]any{"id": id, "teamId": body["teamId"], "scopedId": fmt.Sprintf("aprp_fixture%d", f.creates)}
			if scoped, ok := body["scopedId"]; ok {
				object["scopedId"] = scoped
			}
			f.objects[id] = object
		} else {
			f.updates++
		}
		object["name"], object["steps"], object["updatedAt"] = body["name"], steps, "2026-12-05T12:00:00Z"
		object["description"] = ""
		if description, ok := body["description"]; ok {
			object["description"] = description
		}
		if timeout, ok := body["timeoutSeconds"].(float64); ok && timeout != 0 {
			object["timeoutSeconds"] = timeout
		} else if object["timeoutSeconds"] == nil {
			object["timeoutSeconds"] = float64(2592000)
		}
	case http.MethodGet:
		f.reads++
	case http.MethodDelete:
		if object != nil {
			delete(f.objects, id)
			f.deletes++
		}
		_ = json.NewEncoder(w).Encode(map[string]any{})
		return
	default:
		f.reject(w, r, "unexpected method")
		return
	}
	if object == nil {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
		return
	}
	result := maps.Clone(object)
	steps := make([]any, 0, len(object["steps"].([]any)))
	for _, step := range object["steps"].([]any) {
		steps = append(steps, approvalStepResponse(step.(map[string]any), f.reads%2 == 0))
	}
	result["steps"] = steps
	_ = json.NewEncoder(w).Encode(map[string]any{"data": result})
}

// PAPI reads materialize defaults and regroup approvers; the configured mixed-source
// order is not a stable API response order (serialization/publicapi.go).
func approvalStepResponse(input map[string]any, reverse bool) map[string]any {
	result := map[string]any{"allowSelfApproval": true, "autoApproveSelf": true, "maskApprovers": false, "suppressNotifications": false, "approverJustificationMode": "APPROVER_JUSTIFICATION_MODE_NOT_REQUESTED", "approvers": []any{}}
	maps.Copy(result, input)
	if approvers, ok := result["approvers"].([]any); ok {
		approvers = slices.Clone(approvers)
		for i, item := range approvers {
			approver := maps.Clone(item.(map[string]any))
			if _, ok := approver["notify"]; !ok {
				approver["notify"] = false
			}
			approvers[i] = approver
		}
		if reverse {
			slices.Reverse(approvers)
		}
		result["approvers"] = approvers
	}
	if fallback, ok := input["fallback"].(map[string]any); ok {
		fallback = maps.Clone(fallback)
		fallback["step"] = approvalStepResponse(fallback["step"].(map[string]any), reverse)
		result["fallback"] = fallback
	}
	return result
}

func (f *approvalFixture) reject(w http.ResponseWriter, r *http.Request, reason string) {
	f.unexpected = append(f.unexpected, r.Method+" "+r.URL.String()+": "+reason)
	http.Error(w, `{"message":"unexpected request"}`, http.StatusBadRequest)
}

func (f *approvalFixture) changeName(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objects[id]["name"] = "Changed outside Terraform"
}

func (f *approvalFixture) checkDestroyed(*terraform.State) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.objects) > 0 {
		return fmt.Errorf("approval procedure fixture contains %d undeleted objects", len(f.objects))
	}
	if len(f.unexpected) > 0 {
		return fmt.Errorf("unexpected requests: %v", f.unexpected)
	}
	return nil
}
