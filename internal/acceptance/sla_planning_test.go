package acceptance_test

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestTerraformSLAOmissionOnlyPlan(t *testing.T) {
	terraformExecutable(t)
	f := newScheduleSLAFixture(t)
	config := providerConfig(f.server.URL, false) + `
resource "serval_sla_definition" "test" {
 workspace_id = "workspace-1"
 name = "Omit without editing"
 target_duration_seconds = 3600
 use_calendar_time = true
 attachment_criteria = [{type = "ticket_escalated"}]
}`
	omitted := providerConfig(f.server.URL, false) + `
resource "serval_sla_definition" "test" {
 workspace_id = "workspace-1"
 name = "Omit without editing"
 target_duration_seconds = 3600
 use_calendar_time = true
}`
	resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.destroyed, Steps: []resource.TestStep{
		{Config: config, ConfigPlanChecks: emptyPlans()},
		{Config: omitted, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
		{Config: omitted, ConfigPlanChecks: emptyPlans(), Check: resource.TestCheckResourceAttr(slaAddress, "attachment_criteria.0.type", "ticket_escalated")},
	}})
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.updates != 0 {
		t.Fatalf("omitting unchanged criteria caused %d API updates", f.updates)
	}
}

func TestTerraformSLAMutableMetadata(t *testing.T) {
	terraformExecutable(t)
	f := newScheduleSLAFixture(t)
	config := func(name string, offset int, archived bool) string {
		return providerConfig(f.server.URL, false) + fmt.Sprintf(`
resource "serval_sla_definition" "test" {
 workspace_id = "workspace-1"
 name = %q
 target_duration_seconds = 3600
 use_calendar_time = true
 archived = %t
 action_definitions = [{workflow_id = "00000000-0000-4000-8000-000000000303", offset_seconds = %d}]
}`, name, archived, offset)
	}
	var updatedAt, actionID, actionCreatedAt string
	check := func(newAction, archived bool) resource.TestCheckFunc {
		return func(state *terraform.State) error {
			attributes := state.RootModule().Resources[slaAddress].Primary.Attributes
			currentUpdatedAt := attributes["updated_at"]
			currentActionID := attributes["action_definitions.0.id"]
			currentActionCreatedAt := attributes["action_definitions.0.created_at"]
			if currentUpdatedAt == "" || currentActionID == "" || currentActionCreatedAt == "" {
				return fmt.Errorf("API metadata is missing from state")
			}
			if updatedAt != "" && currentUpdatedAt == updatedAt {
				return fmt.Errorf("updated_at did not change after a real update")
			}
			if actionID != "" && ((currentActionID != actionID) != newAction || (currentActionCreatedAt != actionCreatedAt) != newAction) {
				return fmt.Errorf("action identity/timestamps did not follow the workflow/offset tuple")
			}
			if (attributes["archived_at"] != "") != archived {
				return fmt.Errorf("archived_at did not follow archived state")
			}
			updatedAt, actionID, actionCreatedAt = currentUpdatedAt, currentActionID, currentActionCreatedAt
			return nil
		}
	}
	resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.destroyed, Steps: []resource.TestStep{
		{Config: config("Initial", -60, false), ConfigPlanChecks: emptyPlans(), Check: check(false, false)},
		{Config: config("Renamed", -60, false), ConfigPlanChecks: emptyPlans(), Check: check(false, false)},
		{Config: config("Renamed", 60, false), ConfigPlanChecks: emptyPlans(), Check: check(true, false)},
		{Config: config("Renamed", 60, true), ConfigPlanChecks: emptyPlans(), Check: check(false, true)},
		{Config: config("Renamed", 60, false), ConfigPlanChecks: emptyPlans(), Check: check(false, false)},
	}})
}
