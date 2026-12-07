package acceptance_test

import (
	"fmt"
	"net/http"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const skillAddress = "serval_skill.test"

func TestTerraformCatalystSkillLifecycle(t *testing.T) {
	terraformExecutable(t)
	fixture := newPublishedFixture(t)
	initial := catalystSkillConfig(fixture.server.URL, "Initial", `skill_type = "SKILL_TYPE_CATALYST"`)
	updated := catalystSkillConfig(fixture.server.URL, "Updated", `skill_type = "SKILL_TYPE_CATALYST"`)
	omitted := catalystSkillConfig(fixture.server.URL, "Updated", "")
	changed := catalystSkillConfig(fixture.server.URL, "Edited with omitted kind", "")
	var originalID string
	identity := catalystSkillIdentity(&originalID)
	updates := resource.ConfigPlanChecks{
		PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(skillAddress, plancheck.ResourceActionUpdate)},
		PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: initial, Check: resource.ComposeTestCheckFunc(identity,
				resource.TestCheckResourceAttr(skillAddress, "should_always_use", "true"),
				resource.TestCheckResourceAttr(skillAddress, "channel_filter.channels.#", "0")), ConfigPlanChecks: emptyPlans()},
			{Config: updated, Check: identity, ConfigPlanChecks: updates},
			{ResourceName: skillAddress, ImportState: true, ImportStateVerify: true},
			{Config: omitted, Check: identity, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{Config: changed, Check: identity, ConfigPlanChecks: updates},
			{PreConfig: fixture.unpublish, Config: changed, Check: identity, ConfigPlanChecks: updates},
			{Config: catalystSkillConfig(fixture.server.URL, "Edited with omitted kind", `channel_filter = { channels = ["AGENT_CHANNEL_CHAT"] }`), ExpectError: regexp.MustCompile(`400`)},
			{Config: changed, Check: identity, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{Config: catalystSkillConfig(fixture.server.URL, "Edited with omitted kind", `skill_type = "SKILL_TYPE_HELP_DESK"`), PlanOnly: true, ExpectNonEmptyPlan: true,
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectResourceAction(skillAddress, plancheck.ResourceActionDestroyBeforeCreate)}}},
		},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates["skills"] != 1 || fixture.updates["skills"] != 3 || fixture.deletes["skills"] != 1 {
		t.Fatalf("unexpected skill mutations: creates=%d updates=%d deletes=%d", fixture.creates["skills"], fixture.updates["skills"], fixture.deletes["skills"])
	}
	for _, write := range fixture.writes {
		if write.method == http.MethodPost && write.body["skillType"] != "SKILL_TYPE_CATALYST" {
			t.Fatalf("create did not select Catalyst: %v", write.body)
		}
		if write.method == http.MethodPut {
			if _, present := write.body["skillType"]; present {
				t.Fatalf("update sent immutable skill type: %v", write.body)
			}
		}
	}
	if len(fixture.unexpected) != 0 {
		t.Fatalf("unexpected API requests: %v", fixture.unexpected)
	}
}

func TestTerraformCatalystSkillImportWithoutKind(t *testing.T) {
	terraformExecutable(t)
	fixture := newPublishedFixture(t)
	id := "00000000-0000-4000-8000-000000000201"
	ordinary := map[string]any{
		"id": id, "teamId": "00000000-0000-4000-8000-000000000110", "scopedId": "skill_abcdefghijklmnopqrstuv",
		"name": "Existing Catalyst skill", "description": "Existing Catalyst skill description", "content": "# Existing Catalyst skill\nFollow the documented steps.",
		"skillType": "SKILL_TYPE_CATALYST", "isPublished": true, "hasUnpublishedChanges": false,
		"shouldAlwaysUse": true, "channelFilter": map[string]any{"channels": []any{}},
	}
	fixture.objects["skills"][id] = &publishedObject{ordinary: ordinary, published: clonePublishedMap(ordinary)}
	config := catalystSkillConfig(fixture.server.URL, "Existing Catalyst skill", "")
	importConfig := config + fmt.Sprintf("\nimport {\n  to = serval_skill.test\n  id = %q\n}\n", id)
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
		Steps: []resource.TestStep{
			{Config: importConfig, Check: catalystSkillIdentity(&id), ConfigPlanChecks: emptyPlans()},
			{Config: config, PlanOnly: true, ConfigPlanChecks: emptyPlans()},
			{PreConfig: fixture.unpublish, Config: config, Check: catalystSkillIdentity(&id), ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(skillAddress, plancheck.ResourceActionUpdate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			}},
		},
	})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates["skills"] != 0 || fixture.updates["skills"] != 1 || fixture.deletes["skills"] != 1 {
		t.Fatalf("import changed remote identity: creates=%d updates=%d deletes=%d", fixture.creates["skills"], fixture.updates["skills"], fixture.deletes["skills"])
	}
	if len(fixture.unexpected) != 0 {
		t.Fatalf("unexpected API requests: %v", fixture.unexpected)
	}
}

func catalystSkillIdentity(originalID *string) resource.TestCheckFunc {
	return resource.ComposeTestCheckFunc(resource.TestCheckResourceAttr(skillAddress, "skill_type", "SKILL_TYPE_CATALYST"), func(state *terraform.State) error {
		id := state.RootModule().Resources[skillAddress].Primary.ID
		if *originalID == "" {
			*originalID = id
		} else if id != *originalID {
			return fmt.Errorf("Catalyst skill identity changed: %s -> %s", *originalID, id)
		}
		return nil
	})
}

func catalystSkillConfig(baseURL, name, fields string) string {
	return providerConfig(baseURL, false) + fmt.Sprintf(`
resource "serval_skill" "test" {
  workspace_id = "00000000-0000-4000-8000-000000000110"
  name = %q
  description = %q
  content = %q
  should_always_use = true
  %s
}
`, name, name+" description", "# "+name+"\nFollow the documented steps.", fields)
}
