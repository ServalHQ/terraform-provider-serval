package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/acceptance/testfixtures/legacy"
	generatedform "github.com/ServalHQ/terraform-provider-serval/internal/generatedtf/resources/form"
	generatedskill "github.com/ServalHQ/terraform-provider-serval/internal/generatedtf/resources/skill"
	generatedworkflow "github.com/ServalHQ/terraform-provider-serval/internal/generatedtf/resources/workflow"
	frameworkresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const activationWorkspace = "00000000-0000-4000-8000-000000000110"

type activationKind struct {
	name, resource, endpoint, skillType string
}

var activationKinds = []activationKind{
	{name: "workflow", resource: "workflow", endpoint: "workflows"},
	{name: "form", resource: "form", endpoint: "forms"},
	{name: "helpdesk", resource: "skill", endpoint: "skills", skillType: "SKILL_TYPE_HELP_DESK"},
	{name: "catalyst", resource: "skill", endpoint: "skills", skillType: "SKILL_TYPE_CATALYST"},
}

func (kind activationKind) address() string { return "serval_" + kind.resource + "." + kind.name }

func (kind activationKind) field() string {
	if kind.resource == "form" {
		return "is_enabled"
	}
	return "disabled"
}

func (kind activationKind) apiField() string {
	if kind.resource == "form" {
		return "isEnabled"
	}
	return "disabled"
}

func (kind activationKind) value(enabled bool) bool {
	if kind.resource == "form" {
		return enabled
	}
	return !enabled
}

func TestTerraformActivationLifecycles(t *testing.T) {
	terraformExecutable(t)
	fixture := newPublishedFixture(t)
	disabled, enabled := true, false
	config := func(revision string, disabled *bool) string {
		return activationConfig(providerConfig(fixture.server.URL, false), activationWorkspace, revision, disabled)
	}
	ids := map[string]string{}
	check := func(revision string, active bool) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(activationStateCheck(ids, revision, active), func(*terraform.State) error {
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			for _, kind := range activationKinds {
				object := fixture.objects[kind.endpoint][ids[kind.name]]
				if object == nil || object.ordinary[kind.apiField()] != kind.value(active) || object.ordinary["content"] != activationContent(kind, revision) {
					return fmt.Errorf("%s live activation or saved content changed unexpectedly", kind.name)
				}
				if object.published == nil || object.published["content"] != activationContent(kind, revision) {
					return fmt.Errorf("%s content was not published", kind.name)
				}
			}
			return nil
		})
	}
	initial := config("Initial disabled", &disabled)
	updated := config("Edited disabled", &disabled)
	unmanaged := config("Edited disabled", nil)
	beforeOmittedWrite := 0
	beforeManagedWrite := 0
	checkManagedWrite := func(revision string, active bool) resource.TestCheckFunc {
		return func(*terraform.State) error {
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			writes := fixture.writes[beforeManagedWrite:]
			if len(writes) != len(activationKinds) {
				return fmt.Errorf("expected one managed update per resource, got %d", len(writes))
			}
			for _, kind := range activationKinds {
				found := false
				for _, write := range writes {
					if write.body["name"] != activationName(kind, revision) {
						continue
					}
					found = true
					if write.body["content"] != activationContent(kind, revision) || write.body["isPublished"] != true || write.body[kind.apiField()] != kind.value(active) {
						return fmt.Errorf("%s update did not publish configured content with managed activation", kind.name)
					}
				}
				if !found {
					return fmt.Errorf("%s update omitted configured content", kind.name)
				}
			}
			return nil
		}
	}
	steps := []resource.TestStep{
		{Config: initial, Check: check("Initial disabled", false), ConfigPlanChecks: emptyPlans()},
		{PreConfig: func() { beforeManagedWrite = fixture.writeCount() }, Config: updated, Check: resource.ComposeTestCheckFunc(check("Edited disabled", false), checkManagedWrite("Edited disabled", false)), ConfigPlanChecks: activationUpdatePlans()},
		{PreConfig: fixture.editDrafts, Config: updated, ConfigPlanChecks: activationEmptyPrePlan()},
		{PreConfig: func() { beforeManagedWrite = fixture.writeCount() }, Config: config("Edited disabled", &enabled), Check: resource.ComposeTestCheckFunc(check("Edited disabled", true), checkManagedWrite("Edited disabled", true)), ConfigPlanChecks: activationUpdatePlans()},
		{Config: updated, Check: check("Edited disabled", false), ConfigPlanChecks: activationUpdatePlans()},
		{PreConfig: func() { fixture.setActivation(true) }, Config: updated, Check: check("Edited disabled", false), ConfigPlanChecks: activationUpdatePlans()},
		{Config: unmanaged, Check: check("Edited disabled", false), ConfigPlanChecks: activationEmptyPrePlan()},
		{PreConfig: func() { beforeOmittedWrite = fixture.writeCount() }, Config: config("Unmanaged disabled edit", nil), Check: resource.ComposeTestCheckFunc(check("Unmanaged disabled edit", false), func(*terraform.State) error {
			return fixture.checkOmittedActivation(beforeOmittedWrite)
		}), ConfigPlanChecks: activationUpdatePlans()},
		{PreConfig: func() { fixture.setActivation(true) }, Config: config("Unmanaged disabled edit", nil), Check: check("Unmanaged disabled edit", true), ConfigPlanChecks: activationEmptyPrePlan()},
		{PreConfig: func() { beforeOmittedWrite = fixture.writeCount() }, Config: config("Unmanaged edit", nil), Check: resource.ComposeTestCheckFunc(check("Unmanaged edit", true), func(*terraform.State) error {
			return fixture.checkOmittedActivation(beforeOmittedWrite)
		}), ConfigPlanChecks: activationUpdatePlans()},
		{PreConfig: func() { fixture.setActivation(false) }, Config: config("Unmanaged edit", nil), Check: check("Unmanaged edit", false), ConfigPlanChecks: activationEmptyPrePlan()},
	}
	steps = slices.Insert(steps, 1, activationImportSteps(fixture, false)...)
	steps = append(steps, activationImportSteps(fixture, false)...)
	steps = append(steps,
		resource.TestStep{Config: config("Unmanaged edit", nil), PlanOnly: true},
		resource.TestStep{PreConfig: func() { fixture.setActivationReadFailure(true, false) }, Config: config("Unmanaged edit", nil), PlanOnly: true, ExpectError: regexp.MustCompile(`(?i)(response|object|data|decode)`)},
		resource.TestStep{PreConfig: func() { fixture.setActivationReadFailure(false, true) }, Config: config("Unmanaged edit", nil), PlanOnly: true, ExpectError: regexp.MustCompile(`(?i)(response|object|data|decode)`)},
		resource.TestStep{PreConfig: func() { fixture.setActivationReadFailure(false, false) }, Config: config("Unmanaged edit", nil), Check: check("Unmanaged edit", false), ConfigPlanChecks: activationEmptyPrePlan()},
		resource.TestStep{PreConfig: func() {
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			for _, kind := range activationKinds {
				for _, object := range fixture.objects[kind.endpoint] {
					object.ordinary[kind.apiField()] = "invalid boolean"
				}
			}
		}, Config: config("Unmanaged edit", nil), PlanOnly: true, ExpectError: regexp.MustCompile(`(?i)(response|bool|decode)`)},
		resource.TestStep{PreConfig: func() { fixture.setActivation(false) }, Config: config("Unmanaged edit", nil), Check: check("Unmanaged edit", false), ConfigPlanChecks: activationEmptyPrePlan()},
	)
	resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed, Steps: steps})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if len(fixture.unexpected) != 0 {
		t.Fatalf("unexpected requests: %v", fixture.unexpected)
	}
}

func TestTerraformActivationDataSourcesReadLiveStatus(t *testing.T) {
	terraformExecutable(t)
	fixture := newPublishedFixture(t)
	configuration := providerConfig(fixture.server.URL, false)
	var checks []resource.TestCheckFunc
	for index, kind := range activationKinds {
		id := fmt.Sprintf("00000000-0000-4000-8000-%012d", 400+index)
		ordinary, _ := activationPriorState(kind, id, "Published content")
		published := clonePublishedMap(ordinary)
		ordinary["content"] = "Unpublished UI edit"
		ordinary["disabled"], ordinary["isEnabled"] = true, false
		fixture.objects[kind.endpoint][id] = &publishedObject{ordinary: ordinary, published: published}
		configuration += fmt.Sprintf("\ndata %q %q { id = %q }\n", "serval_"+kind.resource, kind.name, id)
		checks = append(checks,
			resource.TestCheckResourceAttr("data."+kind.address(), kind.field(), fmt.Sprint(kind.value(false))),
			resource.TestCheckResourceAttr("data."+kind.address(), "content", activationContent(kind, "Published content")),
		)
	}
	resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), Steps: []resource.TestStep{
		{Config: configuration, Check: resource.ComposeTestCheckFunc(checks...), ConfigPlanChecks: emptyPlans()},
	}})
	if fixture.writeCount() != 0 {
		t.Fatal("data source reads changed the resource")
	}
}

func TestTerraformActivationCreateFailureRetainsCleanupIdentity(t *testing.T) {
	terraformExecutable(t)
	for _, kind := range activationKinds {
		for _, failure := range []string{"malformed create", "read after create"} {
			t.Run(kind.name+"/"+failure, func(t *testing.T) {
				fixture := newPublishedFixture(t)
				fixture.malformedCreates[kind.endpoint] = failure == "malformed create"
				fixture.failReadAfterCreate[kind.endpoint] = failure == "read after create"
				disabled := true
				configuration := providerConfig(fixture.server.URL, false) + activationResourceConfig(kind, activationWorkspace, "Partial create", &disabled)
				resource.Test(t, resource.TestCase{
					IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
					Steps: []resource.TestStep{{Config: configuration, ExpectError: regexp.MustCompile(`identity has been retained`)}},
				})
				fixture.mu.Lock()
				defer fixture.mu.Unlock()
				if fixture.creates[kind.endpoint] != 1 || fixture.deletes[kind.endpoint] != 1 || len(fixture.unexpected) != 0 {
					t.Fatalf("partial disabled create leaked identity: create=%d delete=%d unexpected=%v", fixture.creates[kind.endpoint], fixture.deletes[kind.endpoint], fixture.unexpected)
				}
				if len(fixture.writes) != 1 || fixture.writes[0].body["isPublished"] != true {
					t.Fatal("partial create did not publish the content")
				}
				if fixture.writes[0].body[kind.apiField()] != kind.value(false) {
					t.Fatal("partial create did not retain disabled intent")
				}
			})
		}
	}
}

func TestTerraformActivationExistingState(t *testing.T) {
	terraformExecutable(t)
	for _, kind := range activationKinds {
		t.Run(kind.name, func(t *testing.T) {
			fixture := newPublishedFixture(t)
			id := "00000000-0000-4000-8000-000000000301"
			ordinary, prior := activationPriorState(kind, id, "Existing disabled")
			ordinary["isEnabled"], ordinary["disabled"] = false, true
			var priorSchema schema.Schema
			switch kind.resource {
			case "workflow":
				priorSchema = generatedworkflow.Schema(context.Background())
				priorSchema.Version = 1
				priorSchema.Attributes["is_enabled"] = schema.BoolAttribute{Computed: true}
				prior["is_enabled"] = false
			case "form":
				priorSchema = generatedform.Schema(context.Background())
				priorSchema.Attributes["is_enabled"] = schema.BoolAttribute{Computed: true}
				prior["is_enabled"] = false
			case "skill":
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
			configuration := providerConfig(fixture.server.URL, false) + activationResourceConfig(kind, activationWorkspace, "Existing disabled", nil)
			resource.Test(t, resource.TestCase{IsUnitTest: true, CheckDestroy: fixture.checkDestroyed, Steps: []resource.TestStep{
				{Config: configuration, ProtoV6ProviderFactories: legacyFactories(func() frameworkresource.Resource {
					return legacy.NewStateResource(kind.resource, priorSchema, string(stateJSON))
				})},
				{Config: configuration, ProtoV6ProviderFactories: factories(), ConfigPlanChecks: activationEmptyPrePlan(), Check: resource.ComposeTestCheckFunc(resource.TestCheckResourceAttr(kind.address(), "id", id), resource.TestCheckResourceAttr(kind.address(), kind.field(), fmt.Sprint(kind.value(false))))},
			}})
			if fixture.writeCount() != 0 {
				t.Fatal("upgrading old state unexpectedly wrote the resource")
			}
		})
	}
}

func activationResourceConfig(kind activationKind, workspace, revision string, disabled *bool) string {
	fields := ""
	if kind.skillType != "" {
		fields += fmt.Sprintf("  skill_type = %q\n", kind.skillType)
	}
	if disabled != nil {
		fields += fmt.Sprintf("  %s = %t\n", kind.field(), kind.value(!*disabled))
	}
	return fmt.Sprintf("\nresource %q %q {\n  workspace_id = %q\n  name = %q\n  description = %q\n  content = %q\n%s}\n",
		"serval_"+kind.resource, kind.name, workspace, activationName(kind, revision), activationName(kind, revision)+" description", activationContent(kind, revision), fields)
}

func activationConfig(provider, workspace, revision string, disabled *bool) string {
	for _, kind := range activationKinds {
		provider += activationResourceConfig(kind, workspace, revision, disabled)
	}
	return provider
}

func activationStateCheck(ids map[string]string, revision string, enabled bool) resource.TestCheckFunc {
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
			for name, value := range map[string]string{kind.field(): fmt.Sprint(kind.value(enabled)), "content": activationContent(kind, revision)} {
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

func activationImportSteps(fixture *publishedFixture, enabled bool) []resource.TestStep {
	var steps []resource.TestStep
	for _, kind := range activationKinds {
		before := 0
		steps = append(steps, resource.TestStep{PreConfig: func() { before = fixture.writeCount() }, ResourceName: kind.address(), ImportState: true, ImportStateVerify: true, ImportStateIdFunc: func(state *terraform.State) (string, error) {
			id := state.RootModule().Resources[kind.address()].Primary.ID
			return id, nil
		}, ImportStateCheck: func(states []*terraform.InstanceState) error {
			if fixture.writeCount() != before || len(states) != 1 || states[0].Attributes[kind.field()] != fmt.Sprint(kind.value(enabled)) {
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
	for _, endpoint := range []string{"workflows", "forms", "skills"} {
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
		for _, field := range []string{"disabled", "isEnabled"} {
			if _, exists := write.body[field]; exists {
				return fmt.Errorf("omitted %s was sent in an API write", field)
			}
		}
	}
	return nil
}

func activationName(kind activationKind, revision string) string { return revision + " " + kind.name }

func activationContent(kind activationKind, revision string) string {
	switch kind.resource {
	case "workflow":
		return fmt.Sprintf("import { workflow } from \"serval/core\";\nexport const main = workflow({ fn: async () => ({ message: %q }) });\n", revision)
	case "form":
		return fmt.Sprintf("import { view, field, Form } from \"serval/forms\";\nexport const main = view({ fn: () => { const [details, Details] = field.text(\"details\", { label: %q }); return <Form><Details required /></Form>; } });\n", revision)
	default:
		return "# " + revision + "\nAsk the requester for the device model before suggesting the documented steps.\n"
	}
}

func activationEmptyPrePlan() resource.ConfigPlanChecks {
	checks := emptyPlans()
	checks.PreApply = []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
	return checks
}

func (f *publishedFixture) writeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.writes)
}

func (f *publishedFixture) setActivationReadFailure(missing, malformed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, endpoint := range []string{"workflows", "forms", "skills"} {
		f.missingReadData[endpoint], f.malformedReadData[endpoint] = missing, malformed
	}
}

func activationPriorState(kind activationKind, id, revision string) (map[string]any, map[string]any) {
	ordinary := map[string]any{"id": id, "teamId": activationWorkspace, "name": activationName(kind, revision), "description": activationName(kind, revision) + " description", "content": activationContent(kind, revision), "isPublished": true, "isEnabled": true, "disabled": false, "hasUnpublishedChanges": false}
	state := map[string]any{"id": id, "workspace_id": activationWorkspace, "name": ordinary["name"], "description": ordinary["description"], "content": ordinary["content"]}
	ordinary["scopedId"], state["scoped_id"] = kind.resource+"_abcdefghijklmnopqrstuv", kind.resource+"_abcdefghijklmnopqrstuv"
	switch kind.resource {
	case "workflow":
		for api, tf := range map[string]string{"requireFormConfirmation": "require_form_confirmation", "showInServiceCatalog": "show_in_service_catalog"} {
			ordinary[api], state[tf] = false, false
		}
		ordinary["serviceCatalogDescription"], state["service_catalog_description"] = "", ""
		ordinary["package"], state["package"] = "", ""
		ordinary["approvalProcedureId"], state["approval_procedure_id"] = nil, nil
		ordinary["isEnabled"], state["is_enabled"] = true, true
	case "form":
		ordinary["workflowIds"], state["workflow_ids"] = []any{}, []any{}
		state["is_enabled"] = true
	case "skill":
		ordinary["skillType"], state["skill_type"] = kind.skillType, kind.skillType
		ordinary["shouldAlwaysUse"], state["should_always_use"] = false, false
		ordinary["channelFilter"], state["channel_filter"] = map[string]any{"channels": []any{}}, map[string]any{"channels": []any{}}
	}
	return ordinary, state
}
