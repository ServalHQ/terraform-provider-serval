package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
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

const draftWorkspace = "00000000-0000-4000-8000-000000000110"

type draftKind struct {
	name, resource, endpoint, skillType string
}

var draftKinds = []draftKind{
	{name: "workflow", resource: "workflow", endpoint: "workflows"},
	{name: "form", resource: "form", endpoint: "forms"},
	{name: "helpdesk", resource: "skill", endpoint: "skills", skillType: "SKILL_TYPE_HELP_DESK"},
	{name: "catalyst", resource: "skill", endpoint: "skills", skillType: "SKILL_TYPE_CATALYST"},
}

func (kind draftKind) address() string { return "serval_" + kind.resource + "." + kind.name }

func TestTerraformDraftResourceLifecycles(t *testing.T) {
	terraformExecutable(t)
	fixture := newPublishedFixture(t)
	fixture.allowDrafts = true
	unpublished, published := false, true
	initial := draftConfig(fixture.server.URL, draftWorkspace, "Initial", &unpublished)
	updated := draftConfig(fixture.server.URL, draftWorkspace, "Updated", &unpublished)
	publish := draftConfig(fixture.server.URL, draftWorkspace, "Updated", &published)
	laterDraft := draftConfig(fixture.server.URL, draftWorkspace, "Later draft", &unpublished)
	ids := map[string]string{}
	check := func(revision string, publish bool, ordinary, deployed string) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(draftStateCheck(ids, revision, publish), fixture.checkDraftViews(ids, ordinary, deployed))
	}
	steps := []resource.TestStep{
		{Config: initial, Check: check("Initial", false, "Initial", ""), ConfigPlanChecks: emptyPlans()},
		{Config: updated, Check: check("Updated", false, "Updated", ""), ConfigPlanChecks: draftUpdatePlans()},
	}
	steps = append(steps, draftImportSteps(fixture, false)...)
	steps = append(steps,
		resource.TestStep{Config: updated, PlanOnly: true},
		resource.TestStep{PreConfig: fixture.editDrafts, Config: updated, Check: check("Updated", false, "Updated", ""), ConfigPlanChecks: draftUpdatePlans()},
		resource.TestStep{Config: publish, Check: check("Updated", true, "Updated", "Updated"), ConfigPlanChecks: draftUpdatePlans()},
		resource.TestStep{PreConfig: fixture.editDrafts, Config: publish, Check: check("Updated", true, "", "Updated"), ConfigPlanChecks: draftEmptyPrePlan()},
	)
	steps = append(steps, draftImportSteps(fixture, true)...)
	steps = append(steps, resource.TestStep{Config: laterDraft, Check: check("Later draft", false, "Later draft", "Updated"), ConfigPlanChecks: draftUpdatePlans()})
	steps = append(steps, draftImportSteps(fixture, false)...)
	steps = append(steps,
		resource.TestStep{Config: laterDraft, PlanOnly: true},
		resource.TestStep{PreConfig: func() { fixture.setDraftReadFailure(true, false) }, Config: laterDraft, PlanOnly: true, ExpectError: regexp.MustCompile(`(?i)(response|object|data|decode)`)},
		resource.TestStep{PreConfig: func() { fixture.setDraftReadFailure(false, true) }, Config: laterDraft, PlanOnly: true, ExpectError: regexp.MustCompile(`(?i)(response|object|data|decode)`)},
		resource.TestStep{PreConfig: func() { fixture.setDraftReadFailure(false, false) }, Config: laterDraft, Check: check("Later draft", false, "Later draft", "Updated"), ConfigPlanChecks: draftEmptyPrePlan()},
		resource.TestStep{Config: draftConfig(fixture.server.URL, draftWorkspace, "Later draft", nil), Check: check("Later draft", true, "Later draft", "Later draft"), ConfigPlanChecks: draftUpdatePlans()},
	)
	resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed, Steps: steps})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	for endpoint, count := range map[string]int{"workflows": 1, "forms": 1, "skills": 2} {
		if fixture.creates[endpoint] != count || fixture.updates[endpoint] != 5*count || fixture.deletes[endpoint] != count {
			t.Errorf("%s unexpected lifecycle writes: create=%d update=%d delete=%d", endpoint, fixture.creates[endpoint], fixture.updates[endpoint], fixture.deletes[endpoint])
		}
	}
	trueWrites, falseWrites := 0, 0
	for _, write := range fixture.writes {
		if _, exists := write.body["disabled"]; exists {
			t.Error("omitted disabled field leaked into the API body")
		}
		if _, exists := write.body["publish"]; exists {
			t.Error("provider-only publish control leaked into the API body")
		}
		if write.body["isPublished"] == true {
			trueWrites++
		} else if write.body["isPublished"] == false {
			falseWrites++
		} else {
			t.Errorf("publication control was omitted: %v", write.body)
		}
	}
	if trueWrites != 8 || falseWrites != 16 || len(fixture.unexpected) != 0 {
		t.Fatalf("unexpected publication writes: true=%d false=%d requests=%v", trueWrites, falseWrites, fixture.unexpected)
	}
}

func TestTerraformDraftCreateFailureRetainsCleanupIdentity(t *testing.T) {
	terraformExecutable(t)
	for _, kind := range draftKinds {
		for _, failure := range []string{"malformed create", "read after create"} {
			t.Run(kind.name+"/"+failure, func(t *testing.T) {
				fixture := newPublishedFixture(t)
				fixture.allowDrafts = true
				fixture.malformedCreates[kind.endpoint] = failure == "malformed create"
				fixture.failReadAfterCreate[kind.endpoint] = failure == "read after create"
				publish := false
				configuration := providerConfig(fixture.server.URL, false) + draftResourceConfig(kind, draftWorkspace, "Partial create", &publish)
				if kind.resource != "form" {
					disabled := true
					configuration = providerConfig(fixture.server.URL, false) + activationResourceConfig(kind, draftWorkspace, "Partial create", publish, &disabled)
				}
				resource.Test(t, resource.TestCase{
					IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed,
					Steps: []resource.TestStep{{Config: configuration, ExpectError: regexp.MustCompile(`identity has been retained`)}},
				})
				fixture.mu.Lock()
				defer fixture.mu.Unlock()
				if fixture.creates[kind.endpoint] != 1 || fixture.deletes[kind.endpoint] != 1 || len(fixture.unexpected) != 0 {
					t.Fatalf("partial draft create leaked identity: create=%d delete=%d unexpected=%v", fixture.creates[kind.endpoint], fixture.deletes[kind.endpoint], fixture.unexpected)
				}
				if len(fixture.writes) != 1 || fixture.writes[0].body["isPublished"] != false {
					t.Fatal("partial create did not retain draft intent")
				}
				if kind.resource != "form" && fixture.writes[0].body["disabled"] != true {
					t.Fatal("partial create did not retain disabled intent")
				}
			})
		}
	}
}

func TestTerraformExistingPublishedStateDefaultsPublish(t *testing.T) {
	terraformExecutable(t)
	for _, kind := range draftKinds {
		t.Run(kind.name, func(t *testing.T) {
			fixture := newPublishedFixture(t)
			id := "00000000-0000-4000-8000-000000000201"
			ordinary, priorState := draftPriorState(kind, id, "Existing")
			fixture.objects[kind.endpoint][id] = &publishedObject{ordinary: clonePublishedMap(ordinary), published: clonePublishedMap(ordinary)}
			fixture.editDrafts()
			var priorSchema schema.Schema
			switch kind.resource {
			case "workflow":
				priorSchema = generatedworkflow.Schema(context.Background())
				priorSchema.Version = 1
			case "form":
				priorSchema = generatedform.Schema(context.Background())
			case "skill":
				priorSchema = generatedskill.Schema(context.Background())
			}
			delete(priorSchema.Attributes, "publish")
			stateJSON, err := json.Marshal(priorState)
			if err != nil {
				t.Fatal(err)
			}
			configuration := providerConfig(fixture.server.URL, false) + draftResourceConfig(kind, draftWorkspace, "Existing", nil)
			resource.Test(t, resource.TestCase{
				IsUnitTest: true, CheckDestroy: fixture.checkDestroyed,
				Steps: []resource.TestStep{
					{Config: configuration, ProtoV6ProviderFactories: legacyFactories(func() frameworkresource.Resource {
						return legacy.NewStateResource(kind.resource, priorSchema, string(stateJSON))
					})},
					{Config: configuration, ProtoV6ProviderFactories: factories(), ConfigPlanChecks: draftEmptyPrePlan(), Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(kind.address(), "id", id),
						resource.TestCheckResourceAttr(kind.address(), "publish", "true"),
						resource.TestCheckResourceAttr(kind.address(), "name", draftName(kind, "Existing")),
					)},
				},
			})
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			if len(fixture.writes) != 0 || fixture.deletes[kind.endpoint] != 1 {
				t.Fatalf("default migration changed the remote object: writes=%d deletes=%d", len(fixture.writes), fixture.deletes[kind.endpoint])
			}
		})
	}
}

func draftImportSteps(fixture *publishedFixture, publish bool) []resource.TestStep {
	steps := make([]resource.TestStep, 0, len(draftKinds))
	for _, kind := range draftKinds {
		before := 0
		steps = append(steps, resource.TestStep{
			PreConfig:    func() { before = fixture.draftWriteCount() },
			ResourceName: kind.address(), ImportState: true, ImportStateVerify: true,
			ImportStateIdFunc: func(state *terraform.State) (string, error) {
				id := state.RootModule().Resources[kind.address()].Primary.ID
				if !publish {
					id += "/false"
				}
				return id, nil
			},
			ImportStateCheck: func(states []*terraform.InstanceState) error {
				if fixture.draftWriteCount() != before {
					return fmt.Errorf("import performed an API write")
				}
				if len(states) != 1 || states[0].Attributes["publish"] != fmt.Sprint(publish) {
					return fmt.Errorf("import did not preserve publication intent %t", publish)
				}
				return nil
			},
		})
		blockImport := steps[len(steps)-1]
		blockImport.ImportStateKind = resource.ImportBlockWithID
		blockImport.ImportStateVerify = false
		steps = append(steps, blockImport)
	}
	return steps
}

func draftConfig(baseURL, workspace, revision string, publish *bool) string {
	configuration := providerConfig(baseURL, false)
	for _, kind := range draftKinds {
		configuration += draftResourceConfig(kind, workspace, revision, publish)
	}
	return configuration
}

func draftResourceConfig(kind draftKind, workspace, revision string, publish *bool) string {
	fields := ""
	if publish != nil {
		fields += fmt.Sprintf("  publish = %t\n", *publish)
	}
	if kind.skillType != "" {
		fields += fmt.Sprintf("  skill_type = %q\n", kind.skillType)
	}
	return fmt.Sprintf("\nresource %q %q {\n  workspace_id = %q\n  name = %q\n  description = %q\n  content = %q\n%s}\n",
		"serval_"+kind.resource, kind.name, workspace, draftName(kind, revision), draftName(kind, revision)+" description", draftContent(kind, revision), fields)
}

func draftName(kind draftKind, revision string) string { return revision + " " + kind.name }

func draftContent(kind draftKind, revision string) string {
	switch kind.resource {
	case "workflow":
		return fmt.Sprintf("import { workflow } from \"serval/core\";\nexport const main = workflow({ fn: async () => ({ message: %q }) });\n", revision)
	case "form":
		return fmt.Sprintf("import { view, field, Form } from \"serval/forms\";\nexport const main = view({ fn: () => { const [details, Details] = field.text(\"details\", { label: %q }); return <Form><Details required /></Form>; } });\n", revision)
	default:
		return "# " + revision + "\nAsk the requester for the device model before suggesting the documented steps.\n"
	}
}

func draftStateCheck(ids map[string]string, revision string, publish bool) resource.TestCheckFunc {
	return func(state *terraform.State) error {
		for _, kind := range draftKinds {
			item := state.RootModule().Resources[kind.address()]
			if item == nil || item.Primary == nil || item.Primary.ID == "" {
				return fmt.Errorf("%s has no resource identity", kind.address())
			}
			if previous := ids[kind.name]; previous != "" && previous != item.Primary.ID {
				return fmt.Errorf("%s identity changed: %s -> %s", kind.name, previous, item.Primary.ID)
			}
			ids[kind.name] = item.Primary.ID
			for field, expected := range map[string]string{"publish": fmt.Sprint(publish), "name": draftName(kind, revision), "content": draftContent(kind, revision)} {
				if item.Primary.Attributes[field] != expected {
					return fmt.Errorf("%s state field %s does not match the managed view", kind.address(), field)
				}
			}
		}
		return nil
	}
}

func draftUpdatePlans() resource.ConfigPlanChecks {
	checks := emptyPlans()
	for _, kind := range draftKinds {
		checks.PreApply = append(checks.PreApply, plancheck.ExpectResourceAction(kind.address(), plancheck.ResourceActionUpdate))
	}
	return checks
}

func draftEmptyPrePlan() resource.ConfigPlanChecks {
	checks := emptyPlans()
	checks.PreApply = []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
	return checks
}

func (f *publishedFixture) checkDraftViews(ids map[string]string, ordinaryRevision, publishedRevision string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, kind := range draftKinds {
			object := f.objects[kind.endpoint][ids[kind.name]]
			if object == nil {
				return fmt.Errorf("%s object missing", kind.name)
			}
			if ordinaryRevision != "" && object.ordinary["content"] != draftContent(kind, ordinaryRevision) {
				return fmt.Errorf("%s latest draft does not match the configured content", kind.name)
			}
			if publishedRevision == "" {
				if object.published != nil || object.ordinary["isPublished"] != false {
					return fmt.Errorf("%s draft write created a publication", kind.name)
				}
			} else if object.published == nil || object.published["content"] != draftContent(kind, publishedRevision) || object.ordinary["isPublished"] != true {
				return fmt.Errorf("%s published content changed unexpectedly", kind.name)
			}
		}
		return nil
	}
}

func (f *publishedFixture) draftWriteCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.writes)
}

func (f *publishedFixture) setDraftReadFailure(missing, malformed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, endpoint := range []string{"workflows", "forms", "skills"} {
		f.missingReadData[endpoint], f.malformedReadData[endpoint] = missing, malformed
	}
}

func draftPriorState(kind draftKind, id, revision string) (map[string]any, map[string]any) {
	ordinary := map[string]any{"id": id, "teamId": draftWorkspace, "name": draftName(kind, revision), "description": draftName(kind, revision) + " description", "content": draftContent(kind, revision), "isPublished": true, "isEnabled": true, "disabled": false, "hasUnpublishedChanges": false}
	state := map[string]any{"id": id, "workspace_id": draftWorkspace, "name": ordinary["name"], "description": ordinary["description"], "content": ordinary["content"]}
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
		ordinary["isEnabled"], state["is_enabled"] = true, true
	case "skill":
		ordinary["skillType"], state["skill_type"] = kind.skillType, kind.skillType
		ordinary["shouldAlwaysUse"], state["should_always_use"] = false, false
		ordinary["channelFilter"], state["channel_filter"] = map[string]any{"channels": []any{}}, map[string]any{"channels": []any{}}
	}
	return ordinary, state
}
