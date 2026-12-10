package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// terraform_data models unknown upstream IDs; targeted ingestion is simulated by
// the write handler, without webhook delivery or scheduled sync.
func TestTerraformExternalRoleReferencesLifecycle(t *testing.T) {
	terraformExecutable(t)
	f := newExternalRoleFixture(t)
	f.delay = 50 * time.Millisecond
	config := f.config(true, "Catalog access")
	var managedID string
	firstPlan := emptyPlans()
	firstPlan.PreApply = []plancheck.PlanCheck{
		plancheck.ExpectUnknownValue("terraform_data.group", tfjsonpath.New("id")),
		plancheck.ExpectResourceAction(roleAddress, plancheck.ResourceActionCreate),
		externalRoleWritePlanCheck{fixture: f},
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.roles.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: config, ConfigPlanChecks: firstPlan, Check: resource.ComposeTestCheckFunc(
				captureRoleID(&managedID), externalRoleStateChecks(),
				func(*terraform.State) error { return f.checkWrites(1, 1) },
			)},
			{ResourceName: roleAddress, ImportState: true, ImportStateVerify: true},
			{Config: config, PlanOnly: true},
			{Config: config, ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectEmptyPlan(), externalRoleWritePlanCheck{fixture: f, attempts: 1}},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan(), externalRoleWritePlanCheck{fixture: f, attempts: 1}},
			}, Check: resource.ComposeTestCheckFunc(checkRoleID(&managedID), externalRoleStateChecks())},
		},
	})
	f.assertDestroyed(t, 1, 0, 2)
}

func TestTerraformExternalRoleReferencesReplaceAndClear(t *testing.T) {
	terraformExecutable(t)
	f := newExternalRoleFixture(t)
	initial := f.config(false, "Catalog access")
	changed := strings.ReplaceAll(initial, `"external-group-one"`, `"external-group-replacement"`)
	directOnly := roleConfig(f.roles.server.URL, "catalog-access", "Catalog access", `linked_roles = { linked_role_ids = ["direct-role"] }`, "")
	var managedID string
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.roles.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: initial, ConfigPlanChecks: emptyPlans(), Check: captureRoleID(&managedID)},
			{PreConfig: func() {
				f.roles.mu.Lock()
				defer f.roles.mu.Unlock()
				f.roles.reverseRelationships = true
			}, Config: changed, ConfigPlanChecks: emptyPlans(), Check: checkRoleID(&managedID)},
			{Config: changed, PlanOnly: true},
			{Config: directOnly, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
				checkRoleID(&managedID),
				resource.TestCheckResourceAttr(roleAddress, "provisioning_method.linked_roles.external_roles.roles.#", "0"),
				resource.TestCheckTypeSetElemAttr(roleAddress, "provisioning_method.linked_roles.linked_role_ids.*", "direct-role"),
			)},
		},
	})
	f.assertDestroyed(t, 1, 2, 3)
}

func TestTerraformExternalRoleReferencesSparseResponses(t *testing.T) {
	terraformExecutable(t)
	for _, shape := range []string{"omitted_wrapper", "null_wrapper", "omitted_roles", "null_roles"} {
		t.Run(shape, func(t *testing.T) {
			f := newExternalRoleFixture(t)
			f.sparseShape = shape
			direct := roleConfig(f.roles.server.URL, "catalog-access", "Catalog access", `linked_roles = { linked_role_ids = ["direct-role"] }`, "")
			mixed := f.config(false, "Catalog access")
			var id string
			checks := resource.ComposeTestCheckFunc(
				checkRoleID(&id),
				resource.TestCheckResourceAttr(roleAddress, "provisioning_method.linked_roles.external_roles.roles.#", "0"),
			)
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.roles.checkDestroyed,
				Steps: []resource.TestStep{
					{Config: direct, ConfigPlanChecks: emptyPlans(), Check: captureRoleID(&id)},
					{ResourceName: roleAddress, ImportState: true, ImportStateVerify: true},
					{Config: mixed, ConfigPlanChecks: emptyPlans(), Check: externalRoleStateChecks()},
					{Config: direct, ConfigPlanChecks: emptyPlans(), Check: checks},
					{Config: direct, PlanOnly: true},
					{Config: direct, ConfigPlanChecks: resource.ConfigPlanChecks{
						PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan(), externalRoleWritePlanCheck{fixture: f, attempts: 3}},
					}, Check: checks},
				},
			})
			f.assertDestroyed(t, 1, 2, 2)
		})
	}
}

func TestTerraformExternalRoleReferencesFailuresBlockCreate(t *testing.T) {
	terraformExecutable(t)
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusTooManyRequests, http.StatusInternalServerError} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			f := newExternalRoleFixture(t)
			f.failureStatus = status
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.roles.checkDestroyed,
				Steps: []resource.TestStep{{Config: f.config(false, "Catalog access"), ExpectError: regexp.MustCompile(fmt.Sprintf("%d", status))}},
			})
			if err := f.checkWrites(1, 0); err != nil {
				t.Fatal(err)
			}
			f.assertDestroyed(t, 0, 0, 0)
		})
	}
}

func TestTerraformExternalRoleReferencesFailedUpdatePreservesRole(t *testing.T) {
	terraformExecutable(t)
	f := newExternalRoleFixture(t)
	initial := f.config(false, "Catalog access")
	changed := strings.ReplaceAll(initial, `"external-group-one"`, `"missing-external-group"`)
	var managedID string
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.roles.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: initial, ConfigPlanChecks: emptyPlans(), Check: captureRoleID(&managedID)},
			{PreConfig: func() { f.setFailure(http.StatusNotFound) }, Config: changed, ExpectError: regexp.MustCompile("404")},
			{PreConfig: func() { f.setFailure(0) }, Config: initial, ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan(), externalRoleWritePlanCheck{fixture: f, attempts: 2}},
			}, Check: resource.ComposeTestCheckFunc(checkRoleID(&managedID), externalRoleStateChecks())},
		},
	})
	f.assertDestroyed(t, 1, 0, 2)
}

func TestTerraformExternalRoleReferencesRetryAfterRejectedCreate(t *testing.T) {
	terraformExecutable(t)
	f := newExternalRoleFixture(t)
	f.failureStatus = http.StatusServiceUnavailable
	config := f.config(false, "Catalog access")
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.roles.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: config, ExpectError: regexp.MustCompile("503")},
			{PreConfig: func() {
				if err := f.checkWrites(1, 0); err != nil {
					t.Fatal(err)
				}
				f.setFailure(0)
			}, Config: config, ConfigPlanChecks: emptyPlans(), Check: externalRoleStateChecks()},
		},
	})
	if err := f.checkWrites(2, 1); err != nil {
		t.Fatal(err)
	}
	f.assertDestroyed(t, 1, 0, 2)
}

func TestTerraformExternalRoleReferencesRequireCompleteSelector(t *testing.T) {
	terraformExecutable(t)
	for _, field := range []string{"source_app_instance_id", "external_app_id", "resource_type", "external_id", "role_name"} {
		t.Run(field, func(t *testing.T) {
			f := newExternalRoleFixture(t)
			config := f.config(false, "Catalog access")
			config = regexp.MustCompile(`(?m)^\s*`+field+` = [^\n]+\n`).ReplaceAllString(config, "\n")
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, ProtoV6ProviderFactories: factories(),
				Steps: []resource.TestStep{{Config: config, ExpectError: regexp.MustCompile(`(?i)(required|missing)`)}},
			})
			if err := f.checkWrites(0, 0); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestTerraformExternalRoleReferencesRejectConfiguredResolution(t *testing.T) {
	terraformExecutable(t)
	f := newExternalRoleFixture(t)
	config := strings.ReplaceAll(f.config(false, "Catalog access"), `role_name = "Member"`, "role_name = \"Member\"\n        resolved_role_id = \"untrusted-role\"")
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{{Config: config, ExpectError: regexp.MustCompile(`(?i)(unconfigurable|read.only|cannot be configured)`)}},
	})
	if err := f.checkWrites(0, 0); err != nil {
		t.Fatal(err)
	}
}

func TestTerraformExternalRoleReferencesRequestPolicy(t *testing.T) {
	terraformExecutable(t)
	f := newExternalRoleFixture(t)
	catalog := newCatalogFixture(t)
	approvals := newApprovalFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/v2/app-resource-roles"):
			f.roles.handle(w, r)
		case strings.HasPrefix(r.URL.Path, "/v2/approval-procedures"):
			approvals.serveHTTP(w, r)
		default:
			catalog.serveHTTP(w, r)
		}
	}))
	t.Cleanup(server.Close)
	config := strings.Replace(f.config(true, "Application User"), "  provisioning_method =", "  requests_enabled = true\n  access_policy_id = serval_access_policy.application.id\n  provisioning_method =", 1)
	config = strings.ReplaceAll(config, f.roles.server.URL, server.URL)
	config += `
resource "serval_approval_procedure" "application" {
  workspace_id = "workspace-existing"
  name = "Application approval"
  steps = [{
    rule = "APPROVAL_PROCEDURE_STEP_RULE_ANY"
    allow_self_approval = true
    auto_approve_self = true
    approvers = [{ notify = true, user = { user_id = "approver-existing" } }]
  }]
}
resource "serval_access_policy" "application" {
  workspace_id = "workspace-existing"
  name = "Application access"
  approval_procedure_id = serval_approval_procedure.application.id
  require_business_justification = true
  max_access_minutes = 0
}
`
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(),
		CheckDestroy: resource.ComposeTestCheckFunc(f.roles.checkDestroyed, catalog.checkDestroyed, approvals.checkDestroyed),
		Steps: []resource.TestStep{
			{Config: config, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
				externalRoleStateChecks(),
				resource.TestCheckResourceAttr(roleAddress, "requests_enabled", "true"),
				resource.TestCheckResourceAttrPair(roleAddress, "access_policy_id", "serval_access_policy.application", "id"),
				resource.TestCheckResourceAttrPair("serval_access_policy.application", "approval_procedure_id", "serval_approval_procedure.application", "id"),
				resource.TestCheckResourceAttr("serval_access_policy.application", "require_business_justification", "true"),
				resource.TestCheckResourceAttr("serval_access_policy.application", "max_access_minutes", "0"),
				resource.TestCheckResourceAttr("serval_approval_procedure.application", "steps.0.allow_self_approval", "true"),
				resource.TestCheckResourceAttr("serval_approval_procedure.application", "steps.0.auto_approve_self", "true"),
				resource.TestCheckTypeSetElemNestedAttrs("serval_approval_procedure.application", "steps.0.approvers.*", map[string]string{"user.user_id": "approver-existing", "notify": "true"}),
			)},
			{Config: config, ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan(), externalRoleWritePlanCheck{fixture: f, attempts: 1}},
			}},
		},
	})
	f.assertDestroyed(t, 1, 0, 2)
}

func externalRoleStateChecks() resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(
		resource.TestCheckResourceAttr(roleAddress, "provisioning_method.linked_roles.linked_role_ids.#", "1"),
		resource.TestCheckTypeSetElemAttr(roleAddress, "provisioning_method.linked_roles.linked_role_ids.*", "direct-role"),
		resource.TestCheckResourceAttr(roleAddress, "provisioning_method.linked_roles.external_roles.roles.#", "2"),
		resource.TestCheckTypeSetElemNestedAttrs(roleAddress, "provisioning_method.linked_roles.external_roles.roles.*", map[string]string{
			"source_app_instance_id": "source-connection", "resource_type": "group", "role_name": "Member", "resolved_role_id": "external-member-1",
		}),
		resource.TestCheckTypeSetElemNestedAttrs(roleAddress, "provisioning_method.linked_roles.external_roles.roles.*", map[string]string{
			"external_id": "external-group-two", "resolved_role_id": "external-member-2",
		}),
	)
}

type externalRoleWritePlanCheck struct {
	fixture  *externalRoleFixture
	attempts int
}

func (c externalRoleWritePlanCheck) CheckPlan(_ context.Context, _ plancheck.CheckPlanRequest, response *plancheck.CheckPlanResponse) {
	c.fixture.roles.mu.Lock()
	defer c.fixture.roles.mu.Unlock()
	if c.fixture.attempts != c.attempts {
		response.Error = fmt.Errorf("plan or refresh performed a write: attempts=%d, expected=%d", c.fixture.attempts, c.attempts)
	}
}

type externalRoleFixture struct {
	roles               *roleFixture
	attempts, completed int
	failureStatus       int
	delay               time.Duration
	sparseShape         string
	sourceInventory     map[string]string
}

func newExternalRoleFixture(t *testing.T) *externalRoleFixture {
	t.Helper()
	f := &externalRoleFixture{roles: newRoleFixture(t), sourceInventory: map[string]string{}}
	f.roles.beforeWrite = f.beforeWrite
	f.roles.transformResponse = f.transformResponse
	return f
}

func (f *externalRoleFixture) beforeWrite(w http.ResponseWriter, r *http.Request, input map[string]any) bool {
	f.attempts++
	if f.failureStatus != 0 {
		w.WriteHeader(f.failureStatus)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": "external role resolution failed"})
		return false
	}
	provisioning, _ := input["provisioningMethod"].(map[string]any)
	linked, _ := provisioning["linkedRoles"].(map[string]any)
	external, _ := linked["externalRoles"].(map[string]any)
	references, _ := external["roles"].([]any)
	for _, raw := range references {
		ref := raw.(map[string]any)
		for _, field := range []string{"sourceAppInstanceId", "externalAppId", "resourceType", "externalId", "roleName"} {
			if value, ok := ref[field].(string); !ok || value == "" {
				w.WriteHeader(http.StatusBadRequest)
				return false
			}
		}
		if _, exists := ref["resolvedRoleId"]; exists {
			w.WriteHeader(http.StatusBadRequest)
			return false
		}
	}
	if f.delay > 0 {
		timer := time.NewTimer(f.delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-r.Context().Done():
			return false
		}
	}
	for _, raw := range references {
		ref := raw.(map[string]any)
		key := ref["externalId"].(string)
		if _, exists := f.sourceInventory[key]; !exists {
			id := "external-member-1"
			if key == "external-group-two" {
				id = "external-member-2"
			} else if key == "external-group-replacement" {
				id = "external-member-3"
			}
			f.sourceInventory[key] = id
		}
	}
	f.completed++
	return true
}

func (f *externalRoleFixture) transformResponse(record map[string]any) {
	provisioning, _ := record["provisioningMethod"].(map[string]any)
	linked, _ := provisioning["linkedRoles"].(map[string]any)
	if linked == nil {
		return
	}
	external, _ := linked["externalRoles"].(map[string]any)
	references, _ := external["roles"].([]any)
	resolved := make([]any, 0, len(references))
	for _, raw := range references {
		ref := maps.Clone(raw.(map[string]any))
		ref["resolvedRoleId"] = f.sourceInventory[ref["externalId"].(string)]
		resolved = append(resolved, ref)
	}
	if f.roles.reverseRelationships {
		slices.Reverse(resolved)
	}
	linked["externalRoles"] = map[string]any{"roles": resolved}
	if len(resolved) == 0 {
		switch f.sparseShape {
		case "omitted_wrapper":
			delete(linked, "externalRoles")
		case "null_wrapper":
			linked["externalRoles"] = nil
		case "omitted_roles":
			linked["externalRoles"] = map[string]any{}
		case "null_roles":
			linked["externalRoles"] = map[string]any{"roles": nil}
		}
	}
}

func (f *externalRoleFixture) config(unknown bool, name string) string {
	app, group := `"external-app"`, `"external-group-one"`
	upstream := ""
	if unknown {
		app, group = "terraform_data.app.id", "terraform_data.group.id"
		upstream = `
resource "terraform_data" "app" {}
resource "terraform_data" "group" {}
resource "terraform_data" "assignment" {
  input = { app_id = terraform_data.app.id, group_id = terraform_data.group.id }
}
`
	}
	provisioning := fmt.Sprintf(`linked_roles = {
    linked_role_ids = ["direct-role"]
    external_roles = { roles = [
      {
        source_app_instance_id = "source-connection"
        external_app_id = %s
        resource_type = "group"
        external_id = %s
        role_name = "Member"
      },
      {
        source_app_instance_id = "source-connection"
        external_app_id = "external-app"
        resource_type = "group"
        external_id = "external-group-two"
        role_name = "Member"
      }
    ] }
  }`, app, group)
	extra := ""
	if unknown {
		extra = "  depends_on = [terraform_data.assignment]"
	}
	return roleConfig(f.roles.server.URL, "catalog-access", name, provisioning, extra) + upstream
}

func (f *externalRoleFixture) setFailure(status int) {
	f.roles.mu.Lock()
	defer f.roles.mu.Unlock()
	f.failureStatus = status
}

func (f *externalRoleFixture) checkWrites(attempts, completed int) error {
	f.roles.mu.Lock()
	defer f.roles.mu.Unlock()
	if f.attempts != attempts || f.completed != completed {
		return fmt.Errorf("unexpected writes: attempts=%d completed=%d; want %d/%d", f.attempts, f.completed, attempts, completed)
	}
	return nil
}

func (f *externalRoleFixture) assertDestroyed(t *testing.T, creates, updates, retained int) {
	t.Helper()
	f.roles.mu.Lock()
	defer f.roles.mu.Unlock()
	if f.roles.creates != creates || f.roles.updates != updates || f.roles.deletes != creates {
		t.Fatalf("unexpected role mutations: creates=%d updates=%d deletes=%d", f.roles.creates, f.roles.updates, f.roles.deletes)
	}
	if len(f.sourceInventory) != retained {
		t.Fatalf("source inventory changed unexpectedly: got %d, want %d retained objects", len(f.sourceInventory), retained)
	}
	for _, id := range f.roles.deleteIDs {
		if _, managed := f.roles.roles[id]; !managed {
			t.Fatalf("destroy attempted to delete an unmanaged role: %s", id)
		}
	}
}
