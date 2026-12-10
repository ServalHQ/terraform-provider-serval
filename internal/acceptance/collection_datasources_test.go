package acceptance_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestTerraformSkillCollectionTypes(t *testing.T) {
	terraformExecutable(t)
	for _, test := range []struct{ name, mode, configured, expected string }{
		{"default help desk", "default_skill_type", "", "SKILL_TYPE_HELP_DESK"},
		{"unspecified help desk", "unspecified_skill_type", "SKILL_TYPE_UNSPECIFIED", "SKILL_TYPE_HELP_DESK"},
		{"explicit help desk", "help_desk_skill_type", "SKILL_TYPE_HELP_DESK", "SKILL_TYPE_HELP_DESK"},
		{"Catalyst", "", "SKILL_TYPE_CATALYST", "SKILL_TYPE_CATALYST"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newListFixture(t)
			fixture.mode = test.mode
			config := fixture.config("skill")
			if test.configured == "" {
				config = strings.ReplaceAll(config, `skill_type = "SKILL_TYPE_CATALYST"`, "")
			} else {
				config = strings.ReplaceAll(config, "SKILL_TYPE_CATALYST", test.configured)
			}
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, ProtoV6ProviderFactories: factories(),
				Steps: []resource.TestStep{{Config: config, Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(listAddress("skill"), "items.#", "2"),
					resource.TestCheckResourceAttr(listAddress("skill"), "items.0.skill_type", test.expected),
				), ConfigPlanChecks: emptyPlans()}},
			})
			fixture.assertRequests(t, "skill")
		})
	}
}

func TestTerraformCollectionEmptyAndForbidden(t *testing.T) {
	terraformExecutable(t)
	kinds := []string{"skill", "form", "access_profile", "access_profile_grant", "approval_procedure"}
	fixture := newListFixture(t)
	fixture.mode = "empty"
	checks := make([]resource.TestCheckFunc, 0, len(kinds))
	for _, kind := range kinds {
		checks = append(checks, resource.TestCheckResourceAttr(listAddress(kind), "items.#", "0"))
	}
	configuration := fixture.config(kinds...)
	resource.Test(t, resource.TestCase{
		IsUnitTest: true, ProtoV6ProviderFactories: factories(),
		Steps: []resource.TestStep{
			{Config: configuration, Check: resource.ComposeTestCheckFunc(checks...), ConfigPlanChecks: emptyPlans()},
			{PreConfig: func() { fixture.setMode("forbidden") }, Config: configuration, PlanOnly: true, ExpectError: regexp.MustCompile(`403`)},
			{PreConfig: func() { fixture.setMode("empty") }, Config: configuration, Check: resource.ComposeTestCheckFunc(checks...), ConfigPlanChecks: emptyPlans()},
		},
	})
	fixture.assertRequests(t, kinds...)
}

func TestTerraformApprovalCollectionRejectsPartialOrMalformedResults(t *testing.T) {
	terraformExecutable(t)
	for _, test := range []struct{ mode, pattern string }{
		{"duplicate_identity", "duplicate"},
		{"malformed_items", "must be an array"},
	} {
		t.Run(test.mode, func(t *testing.T) {
			fixture := newListFixture(t)
			fixture.mode = test.mode
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, ProtoV6ProviderFactories: factories(),
				Steps: []resource.TestStep{{Config: fixture.config("approval_procedure"), ExpectError: regexp.MustCompile(test.pattern)}},
			})
			fixture.assertRequests(t, "approval_procedure")
		})
	}
}
