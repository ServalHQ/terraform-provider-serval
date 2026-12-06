package acceptance_test

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestTerraformWorkspaceOwnedGroup(t *testing.T) {
	terraformExecutable(t)
	fixture := newCatalogFixture(t)
	const address = "serval_group.test"
	var originalID string
	config := func(name, workspace, members string) string {
		return providerConfig(fixture.server.URL, false) + fmt.Sprintf(`
resource "serval_workspace" "first" { name = "First workspace" }
resource "serval_workspace" "second" { name = "Second workspace" }
resource "serval_group" "test" {
  name = %q
  manager_workspace_id = serval_workspace.%s.id
  user_ids = %s
}
`, name, workspace, members)
	}
	empty := config("Empty group", "first", "[]")
	populated := config("Populated group", "first", `["00000000-0000-4000-8000-000000000101", "00000000-0000-4000-8000-000000000102"]`)
	renamed := config("Renamed group", "first", `["00000000-0000-4000-8000-000000000101", "00000000-0000-4000-8000-000000000102"]`)
	sameIdentity := func(state *terraform.State) error {
		if id := state.RootModule().Resources[address].Primary.ID; id != originalID {
			return fmt.Errorf("group changed identity: %s -> %s", originalID, id)
		}
		return nil
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: empty, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
				func(state *terraform.State) error {
					originalID = state.RootModule().Resources[address].Primary.ID
					return nil
				},
				resource.TestCheckResourceAttrPair(address, "manager_workspace_id", "serval_workspace.first", "id"),
				resource.TestCheckResourceAttrPair(address, "configuration_workspace_id", "serval_workspace.first", "id"),
				resource.TestCheckResourceAttrPair(address, "manager_workspace_ids.0", "serval_workspace.first", "id"),
				resource.TestCheckResourceAttr(address, "user_ids.#", "0"),
			)},
			{ResourceName: address, ImportState: true, ImportStateVerify: true},
			{ResourceName: address, ImportState: true, ImportStateKind: resource.ImportBlockWithID},
			{Config: empty, PlanOnly: true},
			{Config: populated, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
				sameIdentity, resource.TestCheckResourceAttr(address, "user_ids.#", "2"),
			)},
			{PreConfig: fixture.reverseCollections, Config: renamed, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(
				sameIdentity,
				resource.TestCheckResourceAttr(address, "name", "Renamed group"),
				resource.TestCheckTypeSetElemAttr(address, "user_ids.*", "00000000-0000-4000-8000-000000000101"),
				resource.TestCheckTypeSetElemAttr(address, "user_ids.*", "00000000-0000-4000-8000-000000000102"),
			)},
			{ResourceName: address, ImportState: true, ImportStateVerify: true},
			{Config: renamed, PlanOnly: true},
			{Config: config("Renamed group", "second", "[]"), ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionReplace)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			}, Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttrPair(address, "manager_workspace_id", "serval_workspace.second", "id"),
				func(state *terraform.State) error {
					if state.RootModule().Resources[address].Primary.ID == originalID {
						return fmt.Errorf("changing the managing workspace retained the group identity")
					}
					return nil
				},
			)},
		},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates["groups"] != 2 {
		t.Fatalf("unexpected group create count: %d", fixture.creates["groups"])
	}
	if len(fixture.unexpected) != 0 {
		t.Fatalf("unexpected API requests: %v", fixture.unexpected)
	}
}
