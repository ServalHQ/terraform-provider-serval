package acceptance_test

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestTerraformWorkflowUpdatePreservesDependentSkill(t *testing.T) {
	terraformExecutable(t)
	published := newPublishedFixture(t)
	profile := newProfileFixture(t)
	profile.omitOptionalSettings = true
	profile.grantTargets = map[string][]any{
		"workflowId": {"00000000-0000-4000-8000-000000000001"},
		"skillId":    {"00000000-0000-4000-8000-000000000002"},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v2/access-profile") {
			profile.serveHTTP(w, r)
		} else {
			published.serveHTTP(w, r)
		}
	}))
	t.Cleanup(server.Close)
	templatePath := filepath.Join(t.TempDir(), "skill.md.tftpl")
	if err := os.WriteFile(templatePath, []byte("# Intake\nRun workflow ${workflow_scoped_id}.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	config := func(content string) string {
		return providerConfig(server.URL, false) + fmt.Sprintf(`
resource "serval_workflow" "test" {
  workspace_id = %[1]q
  name = "Intake"
  description = "Handle an intake request"
  content = %[2]q
}
resource "serval_skill" "test" {
  workspace_id = %[1]q
  name = "Intake skill"
  description = "Invoke the intake workflow"
  content = templatefile(%[3]q, {
    workflow_scoped_id = serval_workflow.test.scoped_id
  })
}
resource "serval_access_profile" "test" {
  workspace_id = %[1]q
  name = "Disabled"
  matching_criteria = {}
}
resource "serval_access_profile_grant" "workflow" {
  access_profile_id = serval_access_profile.test.id
  workflow_id = serval_workflow.test.id
}
resource "serval_access_profile_grant" "skill" {
  access_profile_id = serval_access_profile.test.id
  skill_id = serval_skill.test.id
}
`, profileWorkspaceID, content, templatePath)
	}
	initial := config("export const greeting = \"Initial\";\n")
	updated := config("export const greeting = \"Updated\";\n")
	const workflowAddress = "serval_workflow.test"
	const skillAddress = "serval_skill.test"
	const workflowReference = "wf_abcdefghijklmnopqrstuv"
	const skillContent = "# Intake\nRun workflow " + workflowReference + ".\n"
	addresses := []string{workflowAddress, skillAddress, profileAddress, "serval_access_profile_grant.workflow", "serval_access_profile_grant.skill"}
	before := map[string]map[string]string{}
	var skillPublication map[string]any
	capture := func(state *terraform.State) error {
		for _, address := range addresses {
			before[address] = maps.Clone(state.RootModule().Resources[address].Primary.Attributes)
		}
		published.mu.Lock()
		defer published.mu.Unlock()
		skillPublication = clonePublishedMap(published.objects["skills"][before[skillAddress]["id"]].published)
		return nil
	}
	unchanged := func(state *terraform.State) error {
		for _, address := range addresses {
			got, want := maps.Clone(state.RootModule().Resources[address].Primary.Attributes), maps.Clone(before[address])
			if address == workflowAddress {
				delete(got, "content")
				delete(want, "content")
			}
			if !reflect.DeepEqual(got, want) {
				return fmt.Errorf("%s attributes changed during workflow-only update: got %v; want %v", address, got, want)
			}
		}
		published.mu.Lock()
		defer published.mu.Unlock()
		if published.updates["workflows"] != 1 || published.updates["skills"] != 0 {
			return fmt.Errorf("expected one workflow publication and no skill publication; workflow updates=%d, skill updates=%d", published.updates["workflows"], published.updates["skills"])
		}
		if got := published.objects["skills"][before[skillAddress]["id"]].published; !reflect.DeepEqual(got, skillPublication) {
			return fmt.Errorf("skill publication changed: got %v; want %v", got, skillPublication)
		}
		return nil
	}
	updatePlan := emptyPlans()
	for _, address := range addresses {
		action := plancheck.ResourceActionNoop
		if address == workflowAddress {
			action = plancheck.ResourceActionUpdate
		}
		updatePlan.PreApply = append(updatePlan.PreApply, plancheck.ExpectResourceAction(address, action))
	}
	updatePlan.PreApply = append(updatePlan.PreApply,
		plancheck.ExpectKnownValue(workflowAddress, tfjsonpath.New("scoped_id"), knownvalue.StringExact(workflowReference)),
		plancheck.ExpectKnownValue(skillAddress, tfjsonpath.New("content"), knownvalue.StringExact(skillContent)),
	)
	createPlan := emptyPlans()
	createPlan.PreApply = []plancheck.PlanCheck{
		plancheck.ExpectUnknownValue(workflowAddress, tfjsonpath.New("scoped_id")),
		plancheck.ExpectUnknownValue(skillAddress, tfjsonpath.New("content")),
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(),
		CheckDestroy: resource.ComposeTestCheckFunc(published.checkDestroyed, profile.checkDestroyed),
		Steps: []resource.TestStep{
			{Config: initial, ConfigPlanChecks: createPlan, Check: resource.ComposeTestCheckFunc(capture,
				resource.TestCheckResourceAttr(skillAddress, "content", skillContent),
				resource.TestCheckResourceAttrPair("serval_access_profile_grant.workflow", "workflow_id", workflowAddress, "id"),
				resource.TestCheckResourceAttrPair("serval_access_profile_grant.skill", "skill_id", skillAddress, "id"),
			)},
			{Config: updated, ConfigPlanChecks: updatePlan, Check: unchanged},
			{Config: updated, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
		},
	})
	published.mu.Lock()
	defer published.mu.Unlock()
	if len(published.unexpected) != 0 || published.creates["workflows"] != 1 || published.creates["skills"] != 1 {
		t.Fatalf("unexpected published resource requests: %v; creates=%v", published.unexpected, published.creates)
	}
	profile.mu.Lock()
	defer profile.mu.Unlock()
	if profile.profileCreates != 1 || profile.profileUpdates != 0 || profile.grantCreates != 2 || profile.grantDeletes != 2 {
		t.Fatalf("unexpected profile/grant mutations: profile create=%d update=%d; grant create=%d delete=%d", profile.profileCreates, profile.profileUpdates, profile.grantCreates, profile.grantDeletes)
	}
}
