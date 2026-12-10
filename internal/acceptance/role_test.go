package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/acceptance/testfixtures/legacy"
	frameworkresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const roleAddress = "serval_app_resource_role.test"

func TestTerraformRoleLifecycle(t *testing.T) {
	terraformExecutable(t)
	fixture := newRoleFixture(t)
	linked := roleConfig(fixture.server.URL, "resource-1", "Linked role", `linked_roles = { linked_role_ids = ["synced-member-1", "synced-member-2"] }`, `
  description = "Request access through the AWS app"
  external_id = "external-role"
  access_policy_id = "role-policy"
  requests_enabled = true
  owners = [{ target_id = "owner-1", target_type = "ACCESS_RELATIONSHIP_TARGET_TYPE_USER" }]
`)
	manual := roleConfig(fixture.server.URL, "resource-1", "Manual role", `manual = { team_queue = {} }`, `
  description = ""
  requests_enabled = false
  owners = []
`)
	named := roleConfig(fixture.server.URL, "resource-1", "Assigned role", `manual = { named_assignees = { assignees = [{ assignee_id = "owner-1", assignee_type = "MANUAL_PROVISIONING_ASSIGNEE_TYPE_USER" }] } }`, "")
	custom := roleConfig(fixture.server.URL, "resource-1", "Workflow role", `custom_workflow = { provision_workflow_id = "workflow-1", deprovision_workflow_id = "workflow-2" }`, "")
	builtin := roleConfig(fixture.server.URL, "resource-1", "Builtin role", `builtin_workflow = {}`, "")
	replaced := roleConfig(fixture.server.URL, "resource-2", "Builtin role", `builtin_workflow = {}`, "")
	var originalID string
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: linked, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
				captureRoleID(&originalID),
				resource.TestCheckResourceAttr(roleAddress, "provisioning_method.linked_roles.linked_role_ids.#", "2"),
				resource.TestCheckTypeSetElemNestedAttrs(roleAddress, "owners.*", map[string]string{"target_id": "owner-1"}),
			)},
			{ResourceName: roleAddress, ImportState: true, ImportStateVerify: true},
			{ResourceName: roleAddress, ImportState: true, ImportStateKind: resource.ImportBlockWithID},
			{Config: linked, PlanOnly: true},
			{Config: manual, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
				checkRoleID(&originalID),
				resource.TestCheckResourceAttr(roleAddress, "description", ""),
				resource.TestCheckNoResourceAttr(roleAddress, "external_id"),
				resource.TestCheckResourceAttr(roleAddress, "requests_enabled", "false"),
				resource.TestCheckResourceAttr(roleAddress, "owners.#", "0"),
			)},
			{Config: named, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
				checkRoleID(&originalID),
				resource.TestCheckResourceAttr(roleAddress, "provisioning_method.manual.named_assignees.assignees.0.assignee_id", "owner-1"),
			)},
			{Config: custom, ConfigPlanChecks: emptyPlans(), Check: checkRoleID(&originalID)},
			{Config: builtin, ConfigPlanChecks: emptyPlans(), Check: checkRoleID(&originalID)},
			{PreConfig: func() { fixture.change(originalID, "name", "Changed in UI") }, Config: builtin,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(roleAddress, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				}},
			{Config: replaced, ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(roleAddress, plancheck.ResourceActionReplace)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			}, Check: func(state *terraform.State) error {
				if state.RootModule().Resources[roleAddress].Primary.ID == originalID {
					return fmt.Errorf("parent replacement retained the original role ID")
				}
				return nil
			}},
		},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates != 2 || fixture.deletes != 2 {
		t.Fatalf("unexpected mutation counts: creates=%d deletes=%d", fixture.creates, fixture.deletes)
	}
	if len(fixture.updateBodies) < 3 {
		t.Fatalf("only %d updates reached the API", len(fixture.updateBodies))
	}
	clear := fixture.updateBodies[0]
	for _, key := range []string{"description", "externalId", "accessPolicyId"} {
		if value, exists := clear[key]; !exists || value != "" {
			t.Errorf("explicit empty %s was not sent: %#v", key, clear)
		}
	}
	if value, exists := clear["requestsEnabled"]; !exists || value != false {
		t.Errorf("explicit false was not sent: %#v", clear)
	}
	if !reflect.DeepEqual(clear["owners"], map[string]any{"owners": []any{}}) {
		t.Errorf("owner clear did not send the replacement wrapper: %#v", clear["owners"])
	}
	for _, body := range append(fixture.createBodies, fixture.updateBodies...) {
		if _, exists := body["isIngested"]; exists {
			t.Error("computed isIngested leaked into a mutation")
		}
		owners, exists := body["owners"]
		if !exists {
			continue
		}
		if wrapper, ok := owners.(map[string]any); ok {
			owners = wrapper["owners"]
		}
		for _, owner := range owners.([]any) {
			for key := range owner.(map[string]any) {
				if key != "targetId" && key != "targetType" {
					t.Errorf("read-only owner metadata %q leaked into a mutation", key)
				}
			}
		}
	}
}

func TestTerraformRoleConflictingProvisioningRejected(t *testing.T) {
	terraformExecutable(t)
	fixture := newRoleFixture(t)
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{{
			Config: roleConfig(fixture.server.URL, "resource-1", "Conflicting", `
    builtin_workflow = {}
    linked_roles = { linked_role_ids = ["synced-member-1"] }
`, ""),
			ExpectError: regexp.MustCompile("(?i)(exactly|one of|conflicting|invalid)"),
		}},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates != 0 || fixture.updates != 0 {
		t.Fatalf("conflicting variants reached the API: creates=%d updates=%d", fixture.creates, fixture.updates)
	}
}

func TestTerraformRoleUnorderedRelationships(t *testing.T) {
	terraformExecutable(t)
	fixture := newRoleFixture(t)
	fixture.reverseRelationships = true
	config := roleConfig(fixture.server.URL, "resource-1", "Unordered relationships", `linked_roles = { linked_role_ids = ["synced-member-z", "synced-member-a"] }`, `
  owners = [
    { target_id = "owner-z", target_type = "ACCESS_RELATIONSHIP_TARGET_TYPE_USER" },
    { target_id = "owner-a", target_type = "ACCESS_RELATIONSHIP_TARGET_TYPE_USER" },
  ]
`)
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: config, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
				resource.TestCheckTypeSetElemAttr(roleAddress, "provisioning_method.linked_roles.linked_role_ids.*", "synced-member-z"),
				resource.TestCheckTypeSetElemAttr(roleAddress, "provisioning_method.linked_roles.linked_role_ids.*", "synced-member-a"),
				resource.TestCheckTypeSetElemNestedAttrs(roleAddress, "owners.*", map[string]string{"target_id": "owner-z"}),
				resource.TestCheckTypeSetElemNestedAttrs(roleAddress, "owners.*", map[string]string{"target_id": "owner-a"}),
			)},
			{ResourceName: roleAddress, ImportState: true, ImportStateVerify: true},
			{Config: config, PlanOnly: true},
		},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.updates != 0 {
		t.Fatalf("unordered relationships caused %d corrective updates", fixture.updates)
	}
}

func TestTerraformRoleExternalDeletion(t *testing.T) {
	terraformExecutable(t)
	fixture := newRoleFixture(t)
	config := roleConfig(fixture.server.URL, "resource-1", "Deleted outside Terraform", `builtin_workflow = {}`, "")
	var originalID string
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: config, Check: captureRoleID(&originalID)},
			{PreConfig: func() { fixture.softDelete(originalID) }, Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(roleAddress, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				}, Check: func(state *terraform.State) error {
					if state.RootModule().Resources[roleAddress].Primary.ID == originalID {
						return fmt.Errorf("a soft-deleted role was not recreated")
					}
					return nil
				}},
		},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates != 2 || fixture.deletes != 1 || !fixture.deleted[originalID] {
		t.Fatalf("unexpected soft-deletion recovery: creates=%d deletes=%d tombstone=%v", fixture.creates, fixture.deletes, fixture.deleted[originalID])
	}
}

func TestTerraformRoleOneSidedWorkflow(t *testing.T) {
	terraformExecutable(t)
	fixture := newRoleFixture(t)
	provision := roleConfig(fixture.server.URL, "resource-1", "One-sided workflow", `custom_workflow = { provision_workflow_id = "workflow-1" }`, "")
	deprovision := roleConfig(fixture.server.URL, "resource-1", "One-sided workflow", `custom_workflow = { deprovision_workflow_id = "workflow-2" }`, "")
	var originalID string
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: provision, ConfigPlanChecks: emptyPlans(), Check: captureRoleID(&originalID)},
			{Config: deprovision, ConfigPlanChecks: emptyPlans(), Check: checkRoleID(&originalID)},
		},
	})
}

func TestTerraformRoleEmptyPolicyRejected(t *testing.T) {
	terraformExecutable(t)
	for _, phase := range []string{"create", "update"} {
		t.Run(phase, func(t *testing.T) {
			fixture := newRoleFixture(t)
			valid := roleConfig(fixture.server.URL, "resource-1", "Policy", `builtin_workflow = {}`, `access_policy_id = "role-policy"`)
			invalid := roleConfig(fixture.server.URL, "resource-1", "Policy", `builtin_workflow = {}`, `access_policy_id = ""`)
			steps := []resource.TestStep{{Config: invalid, ExpectError: regexp.MustCompile(`access_policy_id:\s+apijson:\s+input\s+cannot\s+be\s+empty`)}}
			if phase == "update" {
				steps = append([]resource.TestStep{{Config: valid}}, steps...)
				steps = append(steps, resource.TestStep{Config: valid, PlanOnly: true})
			}
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
				Steps: steps,
			})
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			expectedCreates := 0
			if phase == "update" {
				expectedCreates = 1
			}
			if fixture.creates != expectedCreates || fixture.updates != 0 {
				t.Fatalf("invalid policy reached the API: creates=%d updates=%d", fixture.creates, fixture.updates)
			}
		})
	}
}

func TestTerraformRoleUpdateReadFailureRetainsIdentity(t *testing.T) {
	terraformExecutable(t)
	fixture := newRoleFixture(t)
	initial := roleConfig(fixture.server.URL, "resource-1", "Initial", `linked_roles = { linked_role_ids = ["synced-member-1"] }`, "")
	updated := roleConfig(fixture.server.URL, "resource-1", "Updated", `manual = { team_queue = {} }`, "")
	var originalID string
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: initial, Check: captureRoleID(&originalID)},
			{PreConfig: func() { fixture.failReadAfterNextUpdate() }, Config: updated, ExpectError: regexp.MustCompile("403")},
			{Config: updated, ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			}, Check: resource.ComposeTestCheckFunc(checkRoleID(&originalID), resource.TestCheckResourceAttr(roleAddress, "name", "Updated"))},
		},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates != 1 || fixture.updates != 1 || fixture.deletes != 1 {
		t.Fatalf("failed read caused a replay or recreation: creates=%d updates=%d deletes=%d", fixture.creates, fixture.updates, fixture.deletes)
	}
}

func TestTerraformRolePolicyClearing(t *testing.T) {
	terraformExecutable(t)
	fixture := newRoleFixture(t)
	base := roleConfig(fixture.server.URL, "resource-1", "Policy clearing", `linked_roles = { linked_role_ids = ["synced-member-1"] }`, "")
	configured := roleConfig(fixture.server.URL, "resource-1", "Policy clearing", `linked_roles = { linked_role_ids = ["synced-member-1"] }`, `access_policy_id = "role-policy"`)
	var originalID string
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: base, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
				captureRoleID(&originalID), resource.TestCheckNoResourceAttr(roleAddress, "access_policy_id"),
			)},
			{Config: base, PlanOnly: true},
			{Config: configured, ConfigPlanChecks: emptyPlans(), Check: resource.TestCheckResourceAttr(roleAddress, "access_policy_id", "role-policy")},
			{Config: base, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
				checkRoleID(&originalID), resource.TestCheckNoResourceAttr(roleAddress, "access_policy_id"),
			)},
			{Config: base, PlanOnly: true},
		},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates != 1 || fixture.updates != 2 || fixture.deletes != 1 {
		t.Fatalf("unexpected policy mutation counts: creates=%d updates=%d deletes=%d", fixture.creates, fixture.updates, fixture.deletes)
	}
	if value, exists := fixture.createBodies[0]["accessPolicyId"]; !exists || value != "" {
		t.Fatalf("omitted policy did not explicitly request inheritance on create: %#v", fixture.createBodies[0])
	}
	if value, exists := fixture.updateBodies[1]["accessPolicyId"]; !exists || value != "" {
		t.Fatalf("removing the configured override did not reset inheritance: %#v", fixture.updateBodies[1])
	}
}

func TestTerraformRoleLegacyStateUpgrade(t *testing.T) {
	terraformExecutable(t)
	for _, test := range []struct{ name, oldProvisioning, newProvisioning, priorProvisioning, apiProvisioning string }{
		{"builtin", `builtin_workflow = "{}"`, `builtin_workflow = {}`, `{"builtin_workflow":"{}"}`, `{"builtinWorkflow":{}}`},
		{"manual", `manual = { assignees = [{assignee_id = "owner-1", assignee_type = "MANUAL_PROVISIONING_ASSIGNEE_TYPE_USER"}] }`, `manual = { named_assignees = { assignees = [{assignee_id = "owner-1", assignee_type = "MANUAL_PROVISIONING_ASSIGNEE_TYPE_USER"}] } }`, `{"manual":{"assignees":[{"assignee_id":"owner-1","assignee_type":"MANUAL_PROVISIONING_ASSIGNEE_TYPE_USER"}]}}`, `{"manual":{"assignees":[{"assigneeId":"owner-1","assigneeType":"MANUAL_PROVISIONING_ASSIGNEE_TYPE_USER"}]}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newRoleFixture(t)
			var provisioning map[string]any
			if err := json.Unmarshal([]byte(test.apiProvisioning), &provisioning); err != nil {
				t.Fatal(err)
			}
			fixture.roles["legacy-role"] = map[string]any{
				"id": "legacy-role", "resourceId": "resource-1", "name": "Migrated", "description": "",
				"scopedId": "role_abcdefghijklmnopqrstuv", "accessPolicyId": "role-policy", "externalId": nil,
				"requestsEnabled": false, "requireFormConfirmation": false, "isIngested": false,
				"provisioningMethod": provisioning,
			}
			fixture.owners["legacy-role"] = []any{}
			priorState := fmt.Sprintf(`{"id":"legacy-role","resource_id":"resource-1","name":"Migrated","description":"","access_policy_id":"role-policy","requests_enabled":false,"provisioning_method":%s}`, test.priorProvisioning)
			extra := `
  description = ""
  requests_enabled = false
  access_policy_id = "role-policy"
`
			oldConfig := roleConfig(fixture.server.URL, "resource-1", "Migrated", test.oldProvisioning, extra)
			newConfig := roleConfig(fixture.server.URL, "resource-1", "Migrated", test.newProvisioning, extra)
			var originalID string
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, CheckDestroy: fixture.checkDestroyed,
				Steps: []resource.TestStep{
					{Config: oldConfig, ProtoV6ProviderFactories: legacyFactories(func() frameworkresource.Resource {
						return legacy.NewStateResource("app_resource_role", legacy.AppResourceRoleSchema(context.Background()), priorState)
					}), Check: captureRoleID(&originalID)},
					{PreConfig: fixture.upgradeManualResponse, Config: newConfig, ProtoV6ProviderFactories: factories(),
						ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
						Check:            checkRoleID(&originalID)},
				},
			})
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			if fixture.creates != 0 || fixture.updates != 0 || fixture.deletes != 1 {
				t.Fatalf("state migration mutated the remote object: creates=%d updates=%d deletes=%d", fixture.creates, fixture.updates, fixture.deletes)
			}
		})
	}
}

func TestTerraformRoleImportedPolicyClearing(t *testing.T) {
	terraformExecutable(t)
	fixture := newRoleFixture(t)
	fixture.roles["imported-role"] = map[string]any{
		"id": "imported-role", "resourceId": "resource-1", "name": "Imported", "description": "",
		"scopedId": "role_abcdefghijklmnopqrstuv", "accessPolicyId": "role-policy",
		"requestsEnabled": false, "requireFormConfirmation": false, "isIngested": false,
		"provisioningMethod": map[string]any{"builtinWorkflow": map[string]any{}},
	}
	fixture.owners["imported-role"] = []any{}
	configured := roleConfig(fixture.server.URL, "resource-1", "Imported", `builtin_workflow = {}`, `access_policy_id = "role-policy"`)
	omitted := roleConfig(fixture.server.URL, "resource-1", "Imported", `builtin_workflow = {}`, "")
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: configured + `
import {
  to = serval_app_resource_role.test
  id = "imported-role"
}
`, ConfigPlanChecks: emptyPlans()},
			{Config: configured, PlanOnly: true},
			{Config: omitted, ConfigPlanChecks: emptyPlans(), Check: resource.TestCheckNoResourceAttr(roleAddress, "access_policy_id")},
		},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates != 0 || fixture.updates != 1 || fixture.deletes != 1 {
		t.Fatalf("unexpected imported role mutation counts: creates=%d updates=%d deletes=%d", fixture.creates, fixture.updates, fixture.deletes)
	}
}

func TestTerraformRoleScopedIdentityReplacement(t *testing.T) {
	terraformExecutable(t)
	fixture := newRoleFixture(t)
	explicit := roleConfig(fixture.server.URL, "resource-1", "Scoped", `builtin_workflow = {}`, `scoped_id = "role_abcdefghijklmnopqrstuv"`)
	auto := roleConfig(fixture.server.URL, "resource-2", "Scoped", `builtin_workflow = {}`, "")
	changed := roleConfig(fixture.server.URL, "resource-2", "Scoped", `builtin_workflow = {}`, `scoped_id = "role_ABCDEFGHIJKLMNOPQRSTUV"`)
	replacementPlan := resource.ConfigPlanChecks{
		PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(roleAddress, plancheck.ResourceActionReplace)},
		PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: explicit, ConfigPlanChecks: emptyPlans()},
			{Config: auto, ConfigPlanChecks: replacementPlan, Check: resource.TestCheckResourceAttr(roleAddress, "scoped_id", "role_0000000000000000000002")},
			{Config: changed, ConfigPlanChecks: replacementPlan, Check: resource.TestCheckResourceAttr(roleAddress, "scoped_id", "role_ABCDEFGHIJKLMNOPQRSTUV")},
			{Config: auto, PlanOnly: true},
		},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates != 3 || fixture.updates != 0 || fixture.deletes != 3 {
		t.Fatalf("unexpected scoped identity mutations: creates=%d updates=%d deletes=%d", fixture.creates, fixture.updates, fixture.deletes)
	}
	if _, exists := fixture.createBodies[1]["scopedId"]; exists {
		t.Fatal("unconfigured replacement reused the previous scoped ID")
	}
}

func TestTerraformRoleMalformedCreateRetainsCleanupIdentity(t *testing.T) {
	terraformExecutable(t)
	fixture := newRoleFixture(t)
	fixture.malformedCreate = true
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{{
			Config:      roleConfig(fixture.server.URL, "resource-1", "Created but malformed", `linked_roles = { linked_role_ids = ["synced-member-1"] }`, ""),
			ExpectError: regexp.MustCompile("identity has been retained"),
		}},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates != 1 || fixture.deletes != 1 {
		t.Fatalf("partial create did not retain an identity for cleanup: creates=%d deletes=%d", fixture.creates, fixture.deletes)
	}
}

func TestTerraformRoleLinksToReadOnlySyncedRole(t *testing.T) {
	terraformExecutable(t)
	fixture := newRoleFixture(t)
	config := roleConfig(fixture.server.URL, "aws-resource", "AWS administrator", `linked_roles = { linked_role_ids = [data.serval_app_resource_role.synced.id] }`, "") + `
data "serval_app_resource_role" "synced" {
  id = "synced-member-1"
}
`
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{{Config: config, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr("data.serval_app_resource_role.synced", "is_ingested", "true"),
			resource.TestCheckResourceAttr("data.serval_app_resource_role.synced", "name", "Member"),
			resource.TestCheckTypeSetElemAttr(roleAddress, "provisioning_method.linked_roles.linked_role_ids.*", "synced-member-1"),
		)}},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates != 1 || fixture.updates != 0 || fixture.deletes != 1 {
		t.Fatalf("lookup caused unexpected mutations: creates=%d updates=%d deletes=%d", fixture.creates, fixture.updates, fixture.deletes)
	}
}

func roleConfig(baseURL, parent, name, provisioning, extra string) string {
	return providerConfig(baseURL, false) + fmt.Sprintf(`resource "serval_app_resource_role" "test" {
  resource_id = %q
  name = %q
  provisioning_method = { %s }
%s
}
`, parent, name, provisioning, extra)
}

func captureRoleID(destination *string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		*destination = state.RootModule().Resources[roleAddress].Primary.ID
		if *destination == "" {
			return fmt.Errorf("role identity is empty")
		}
		return nil
	}
}

func checkRoleID(expected *string) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		if got := state.RootModule().Resources[roleAddress].Primary.ID; got != *expected {
			return fmt.Errorf("role identity changed from %q to %q", *expected, got)
		}
		return nil
	}
}

type roleFixture struct {
	mu                         sync.Mutex
	server                     *httptest.Server
	roles                      map[string]map[string]any
	deleted                    map[string]bool
	owners                     map[string][]any
	createBodies, updateBodies []map[string]any
	deleteIDs                  []string
	creates, updates, deletes  int
	malformedCreate            bool
	reverseRelationships       bool
	readAfterUpdateFails       bool
	nextReadStatus             int
	requireDeletedFilter       bool
	beforeWrite                func(http.ResponseWriter, *http.Request, map[string]any) bool
	transformResponse          func(map[string]any)
}

func newRoleFixture(t *testing.T) *roleFixture {
	t.Helper()
	fixture := &roleFixture{roles: map[string]map[string]any{}, deleted: map[string]bool{}, owners: map[string][]any{}, requireDeletedFilter: true}
	fixture.server = httptest.NewServer(http.HandlerFunc(fixture.handle))
	t.Cleanup(fixture.server.Close)
	return fixture
}

func (f *roleFixture) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.Header.Get("Authorization") != "Bearer test-token" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var input map[string]any
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if f.beforeWrite != nil && !f.beforeWrite(w, r, input) {
			return
		}
	}
	if r.Method == http.MethodPost && r.URL.Path == "/v2/app-resource-roles" {
		f.creates++
		f.createBodies = append(f.createBodies, input)
		id := fmt.Sprintf("role-%d", f.creates)
		record := map[string]any{
			"id": id, "scopedId": fmt.Sprintf("role_%022d", f.creates), "description": "",
			"requestsEnabled": false, "requireFormConfirmation": false, "isIngested": false,
			"accessPolicyId": "inherited-policy", "externalId": nil,
		}
		for key, value := range input {
			if key != "owners" {
				record[key] = value
			}
		}
		if value, exists := input["accessPolicyId"]; exists && value == "" {
			record["accessPolicyId"] = nil
		}
		f.roles[id] = record
		f.owners[id] = []any{}
		if owners, ok := input["owners"].([]any); ok {
			f.setOwners(id, owners)
		}
		if f.malformedCreate {
			f.malformedCreate = false
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"id": id, "requestsEnabled": "not-a-boolean"}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": f.responseRole(record)})
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/v2/app-resource-roles/") {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/v2/app-resource-roles/")
	if r.Method == http.MethodDelete {
		f.deleteIDs = append(f.deleteIDs, id)
	}
	if r.Method == http.MethodGet && f.requireDeletedFilter && r.URL.Query().Get("includeDeleted") != "false" {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"Terraform reads must request includeDeleted=false"}`))
		return
	}
	if id == "synced-member-1" && r.Method == http.MethodGet {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"id": id, "resourceId": "okta-group-resource", "name": "Member", "isIngested": true,
			"provisioningMethod": map[string]any{"builtinWorkflow": map[string]any{}},
		}, "owners": []any{}})
		return
	}
	record, exists := f.roles[id]
	if !exists || f.deleted[id] && (r.Method != http.MethodGet || r.URL.Query().Get("includeDeleted") == "false") {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	switch r.Method {
	case http.MethodGet:
		if f.nextReadStatus != 0 {
			w.WriteHeader(f.nextReadStatus)
			f.nextReadStatus = 0
			return
		}
		owners := slices.Clone(f.owners[id])
		if f.reverseRelationships {
			slices.Reverse(owners)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": f.responseRole(record), "owners": owners})
	case http.MethodPut:
		f.updates++
		f.updateBodies = append(f.updateBodies, input)
		for key, value := range input {
			if key != "owners" {
				record[key] = value
			}
		}
		if value, exists := input["accessPolicyId"]; exists && value == "" {
			record["accessPolicyId"] = nil
		}
		if value, exists := input["externalId"]; exists && value == "" {
			record["externalId"] = nil
		}
		if owners, ok := input["owners"].(map[string]any); ok {
			if list, ok := owners["owners"].([]any); ok {
				f.setOwners(id, list)
			}
		}
		if f.readAfterUpdateFails {
			f.nextReadStatus = http.StatusForbidden
			f.readAfterUpdateFails = false
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": f.responseRole(record)})
	case http.MethodDelete:
		f.deleted[id] = true
		f.deletes++
		_, _ = w.Write([]byte(`{}`))
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *roleFixture) responseRole(record map[string]any) map[string]any {
	result := maps.Clone(record)
	if f.transformResponse != nil {
		defer f.transformResponse(result)
	}
	provisioning, _ := record["provisioningMethod"].(map[string]any)
	if provisioning == nil {
		return result
	}
	result["provisioningMethod"] = maps.Clone(provisioning)
	provisioning = result["provisioningMethod"].(map[string]any)
	if custom, ok := provisioning["customWorkflow"].(map[string]any); ok {
		custom = maps.Clone(custom)
		provisioning["customWorkflow"] = custom
		for _, field := range []string{"provisionWorkflowId", "deprovisionWorkflowId"} {
			if _, exists := custom[field]; !exists {
				custom[field] = ""
			}
		}
	}
	linked, _ := provisioning["linkedRoles"].(map[string]any)
	if linked == nil {
		return result
	}
	provisioning["linkedRoles"] = maps.Clone(linked)
	linked = provisioning["linkedRoles"].(map[string]any)
	if _, exists := linked["linkedServalGroups"]; !exists {
		linked["linkedServalGroups"] = map[string]any{"ids": []any{}}
	}
	if _, exists := linked["externalRoles"]; !exists {
		linked["externalRoles"] = map[string]any{"roles": []any{}}
	}
	ids, _ := linked["linkedRoleIds"].([]any)
	ids = slices.Clone(ids)
	if ids == nil {
		ids = []any{}
	}
	if f.reverseRelationships {
		slices.Reverse(ids)
	}
	linked["linkedRoleIds"] = ids
	return result
}

func (f *roleFixture) setOwners(id string, owners []any) {
	f.owners[id] = make([]any, 0, len(owners))
	for i, item := range owners {
		owner := item.(map[string]any)
		f.owners[id] = append(f.owners[id], map[string]any{
			"id": fmt.Sprintf("relationship-%d", i), "targetId": owner["targetId"], "targetType": owner["targetType"],
			"subjectId": id, "subjectType": "ACCESS_RELATIONSHIP_SUBJECT_TYPE_ENTITLEMENT", "relationshipType": "ACCESS_RELATIONSHIP_TYPE_OWNER",
			"createdAt": "2026-01-01T00:00:00Z",
		})
	}
}

func (f *roleFixture) change(id, field string, value any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.roles[id][field] = value
}

func (f *roleFixture) failReadAfterNextUpdate() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.readAfterUpdateFails = true
}

func (f *roleFixture) upgradeManualResponse() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requireDeletedFilter = true
	for _, role := range f.roles {
		provisioning, _ := role["provisioningMethod"].(map[string]any)
		manual, _ := provisioning["manual"].(map[string]any)
		if assignees, exists := manual["assignees"]; exists {
			manual["namedAssignees"] = map[string]any{"assignees": assignees}
			delete(manual, "assignees")
		}
	}
}

func (f *roleFixture) checkDestroyed(*terraform.State) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id := range f.roles {
		if !f.deleted[id] {
			return fmt.Errorf("role %s remains after destroy", id)
		}
	}
	return nil
}

func (f *roleFixture) softDelete(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted[id] = true
}
