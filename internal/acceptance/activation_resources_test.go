package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/acceptance/testfixtures/legacy"
	generatedskill "github.com/ServalHQ/terraform-provider-serval/internal/generatedtf/resources/skill"
	generatedworkflow "github.com/ServalHQ/terraform-provider-serval/internal/generatedtf/resources/workflow"
	frameworkresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

var activationKinds = []draftKind{draftKinds[0], draftKinds[2], draftKinds[3]}

func TestTerraformActivationLifecycles(t *testing.T) {
	terraformExecutable(t)
	for _, initiallyPublished := range []bool{false, true} {
		t.Run(fmt.Sprintf("published=%t", initiallyPublished), func(t *testing.T) {
			fixture := newPublishedFixture(t)
			fixture.allowDrafts = true
			disabled, enabled := true, false
			config := func(revision string, publish bool, disabled *bool) string {
				return activationConfig(providerConfig(fixture.server.URL, false), draftWorkspace, revision, publish, disabled)
			}
			ids := map[string]string{}
			check := func(revision string, publish, active bool, deployed string) resource.TestCheckFunc {
				return resource.ComposeTestCheckFunc(activationStateCheck(ids, revision, publish, active), func(*terraform.State) error {
					fixture.mu.Lock()
					defer fixture.mu.Unlock()
					for _, kind := range activationKinds {
						object := fixture.objects[kind.endpoint][ids[kind.name]]
						if object.ordinary["disabled"] != !active || object.ordinary["content"] != draftContent(kind, revision) {
							return fmt.Errorf("%s live activation or saved content changed unexpectedly", kind.name)
						}
						if deployed == "" && object.published != nil || deployed != "" && (object.published == nil || object.published["content"] != draftContent(kind, deployed)) {
							return fmt.Errorf("%s publication changed unexpectedly", kind.name)
						}
					}
					return nil
				})
			}
			publication := func(revision string) string {
				if initiallyPublished {
					return revision
				}
				return ""
			}
			initial := config("Initial disabled", initiallyPublished, &disabled)
			updated := config("Edited disabled", initiallyPublished, &disabled)
			later := config("Later draft", false, &disabled)
			unmanaged := config("Later draft", false, nil)
			beforeOmittedWrite := 0
			steps := []resource.TestStep{
				{Config: initial, Check: check("Initial disabled", initiallyPublished, false, publication("Initial disabled")), ConfigPlanChecks: emptyPlans()},
				{Config: updated, Check: check("Edited disabled", initiallyPublished, false, publication("Edited disabled")), ConfigPlanChecks: activationUpdatePlans()},
				{Config: config("Edited disabled", initiallyPublished, &enabled), Check: check("Edited disabled", initiallyPublished, true, publication("Edited disabled")), ConfigPlanChecks: activationUpdatePlans()},
				{Config: updated, Check: check("Edited disabled", initiallyPublished, false, publication("Edited disabled")), ConfigPlanChecks: activationUpdatePlans()},
				{Config: config("Published disabled", true, &disabled), Check: check("Published disabled", true, false, "Published disabled"), ConfigPlanChecks: activationUpdatePlans()},
				{Config: config("Published disabled", true, nil), Check: check("Published disabled", true, false, "Published disabled"), ConfigPlanChecks: draftEmptyPrePlan()},
				{PreConfig: func() { fixture.setActivation(true) }, Config: config("Published disabled", true, nil), Check: check("Published disabled", true, true, "Published disabled"), ConfigPlanChecks: draftEmptyPrePlan()},
				{PreConfig: func() { fixture.setActivation(false) }, Config: config("Published disabled", true, nil), Check: check("Published disabled", true, false, "Published disabled"), ConfigPlanChecks: draftEmptyPrePlan()},
				{Config: later, Check: check("Later draft", false, false, "Published disabled"), ConfigPlanChecks: activationUpdatePlans()},
				{PreConfig: func() { fixture.setActivation(true) }, Config: later, Check: check("Later draft", false, false, "Published disabled"), ConfigPlanChecks: activationUpdatePlans()},
				{Config: unmanaged, Check: check("Later draft", false, false, "Published disabled"), ConfigPlanChecks: draftEmptyPrePlan()},
				{PreConfig: func() { fixture.setActivation(true) }, Config: unmanaged, Check: check("Later draft", false, true, "Published disabled"), ConfigPlanChecks: draftEmptyPrePlan()},
				{PreConfig: func() { beforeOmittedWrite = fixture.draftWriteCount() }, Config: config("Unmanaged edit", false, nil), Check: resource.ComposeTestCheckFunc(check("Unmanaged edit", false, true, "Published disabled"), func(*terraform.State) error {
					return fixture.checkOmittedActivation(beforeOmittedWrite)
				}), ConfigPlanChecks: activationUpdatePlans()},
				{PreConfig: func() { fixture.setActivation(false) }, Config: config("Unmanaged edit", false, nil), Check: check("Unmanaged edit", false, false, "Published disabled"), ConfigPlanChecks: draftEmptyPrePlan()},
			}
			steps = slices.Insert(steps, 1, activationImportSteps(fixture, initiallyPublished, false)...)
			steps = append(steps, activationImportSteps(fixture, false, false)...)
			steps = append(steps,
				resource.TestStep{Config: config("Unmanaged edit", false, nil), PlanOnly: true},
				resource.TestStep{PreConfig: func() { fixture.setDraftReadFailure(true, false) }, Config: config("Unmanaged edit", false, nil), PlanOnly: true, ExpectError: regexp.MustCompile(`(?i)(response|object|data|decode)`)},
				resource.TestStep{PreConfig: func() { fixture.setDraftReadFailure(false, false) }, Config: config("Unmanaged edit", false, nil), Check: check("Unmanaged edit", false, false, "Published disabled"), ConfigPlanChecks: draftEmptyPrePlan()},
				resource.TestStep{PreConfig: func() {
					fixture.mu.Lock()
					defer fixture.mu.Unlock()
					for _, endpoint := range []string{"workflows", "skills"} {
						for _, object := range fixture.objects[endpoint] {
							object.ordinary["disabled"] = "invalid boolean"
						}
					}
				}, Config: config("Unmanaged edit", false, nil), PlanOnly: true, ExpectError: regexp.MustCompile(`(?i)(response|bool|decode)`)},
				resource.TestStep{PreConfig: func() { fixture.setActivation(false) }, Config: config("Unmanaged edit", false, nil), Check: check("Unmanaged edit", false, false, "Published disabled"), ConfigPlanChecks: draftEmptyPrePlan()},
			)
			resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed, Steps: steps})
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			if len(fixture.unexpected) != 0 {
				t.Fatalf("unexpected requests: %v", fixture.unexpected)
			}
		})
	}
}

func TestTerraformActivationExistingState(t *testing.T) {
	terraformExecutable(t)
	for _, kind := range activationKinds {
		t.Run(kind.name, func(t *testing.T) {
			fixture := newPublishedFixture(t)
			id := "00000000-0000-4000-8000-000000000301"
			ordinary, prior := draftPriorState(kind, id, "Existing disabled")
			ordinary["isEnabled"], ordinary["disabled"] = false, true
			prior["publish"] = true
			var priorSchema schema.Schema
			if kind.resource == "workflow" {
				priorSchema = generatedworkflow.Schema(context.Background())
				priorSchema.Version = 1
				priorSchema.Attributes["is_enabled"] = schema.BoolAttribute{Computed: true}
				prior["is_enabled"] = false
			} else {
				priorSchema = generatedskill.Schema(context.Background())
				delete(priorSchema.Attributes, "is_enabled")
				delete(prior, "is_enabled")
			}
			delete(priorSchema.Attributes, "disabled")
			delete(prior, "disabled")
			fixture.objects[kind.endpoint][id] = &publishedObject{ordinary: ordinary, published: clonePublishedMap(ordinary)}
			stateJSON, err := json.Marshal(prior)
			if err != nil {
				t.Fatal(err)
			}
			configuration := providerConfig(fixture.server.URL, false) + activationResourceConfig(kind, draftWorkspace, "Existing disabled", true, nil)
			resource.Test(t, resource.TestCase{IsUnitTest: true, CheckDestroy: fixture.checkDestroyed, Steps: []resource.TestStep{
				{Config: configuration, ProtoV6ProviderFactories: legacyFactories(func() frameworkresource.Resource {
					return legacy.NewStateResource(kind.resource, priorSchema, string(stateJSON))
				})},
				{Config: configuration, ProtoV6ProviderFactories: factories(), ConfigPlanChecks: draftEmptyPrePlan(), Check: resource.ComposeTestCheckFunc(resource.TestCheckResourceAttr(kind.address(), "id", id), resource.TestCheckResourceAttr(kind.address(), "disabled", "true"))},
			}})
			if fixture.draftWriteCount() != 0 {
				t.Fatal("upgrading old state unexpectedly wrote the resource")
			}
		})
	}
}

func activationResourceConfig(kind draftKind, workspace, revision string, publish bool, disabled *bool) string {
	configuration := draftResourceConfig(kind, workspace, revision, &publish)
	if disabled != nil {
		configuration = strings.TrimSuffix(configuration, "}\n") + fmt.Sprintf("  disabled = %t\n}\n", *disabled)
	}
	return configuration
}

func activationConfig(provider, workspace, revision string, publish bool, disabled *bool) string {
	for _, kind := range activationKinds {
		provider += activationResourceConfig(kind, workspace, revision, publish, disabled)
	}
	return provider
}

func activationStateCheck(ids map[string]string, revision string, publish, enabled bool) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		for _, kind := range activationKinds {
			item := state.RootModule().Resources[kind.address()]
			if item == nil || item.Primary == nil || item.Primary.ID == "" {
				return fmt.Errorf("%s has no identity", kind.name)
			}
			if prior := ids[kind.name]; prior != "" && prior != item.Primary.ID {
				return fmt.Errorf("%s identity changed", kind.name)
			}
			ids[kind.name] = item.Primary.ID
			if kind.resource == "workflow" && item.Primary.Attributes["is_enabled"] != fmt.Sprint(enabled) {
				return fmt.Errorf("workflow is_enabled did not reflect the live activation flag")
			}
			for name, value := range map[string]string{"publish": fmt.Sprint(publish), "disabled": fmt.Sprint(!enabled), "content": draftContent(kind, revision)} {
				if item.Primary.Attributes[name] != value {
					return fmt.Errorf("%s %s: got %q, want %q", kind.name, name, item.Primary.Attributes[name], value)
				}
			}
		}
		return nil
	}
}

func activationUpdatePlans() resource.ConfigPlanChecks {
	checks := emptyPlans()
	for _, kind := range activationKinds {
		checks.PreApply = append(checks.PreApply, plancheck.ExpectResourceAction(kind.address(), plancheck.ResourceActionUpdate))
	}
	return checks
}

func activationImportSteps(fixture *publishedFixture, publish, enabled bool) []resource.TestStep {
	var steps []resource.TestStep
	for _, kind := range activationKinds {
		before := 0
		steps = append(steps, resource.TestStep{PreConfig: func() { before = fixture.draftWriteCount() }, ResourceName: kind.address(), ImportState: true, ImportStateVerify: true, ImportStateIdFunc: func(state *terraform.State) (string, error) {
			id := state.RootModule().Resources[kind.address()].Primary.ID
			if !publish {
				id += "/false"
			}
			return id, nil
		}, ImportStateCheck: func(states []*terraform.InstanceState) error {
			if fixture.draftWriteCount() != before || len(states) != 1 || states[0].Attributes["disabled"] != fmt.Sprint(!enabled) {
				return fmt.Errorf("import wrote the object or lost its activation")
			}
			return nil
		}})
	}
	return steps
}

func (f *publishedFixture) setActivation(enabled bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, endpoint := range []string{"workflows", "skills"} {
		for _, object := range f.objects[endpoint] {
			object.ordinary["isEnabled"], object.ordinary["disabled"] = enabled, !enabled
		}
	}
}

func (f *publishedFixture) checkOmittedActivation(start int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.writes)-start != len(activationKinds) {
		return fmt.Errorf("expected one content update per resource")
	}
	for _, write := range f.writes[start:] {
		if _, exists := write.body["disabled"]; exists {
			return fmt.Errorf("omitted disabled was sent in an API write")
		}
	}
	return nil
}
