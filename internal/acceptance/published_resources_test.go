package acceptance_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestTerraformPublishedResourceLifecycles(t *testing.T) {
	terraformExecutable(t)
	fixture := newPublishedFixture(t)
	initial, updated := publishedConfig(fixture.server.URL, false), publishedConfig(fixture.server.URL, true)
	ids := map[string]string{}
	identity := func(state *terraform.State) error {
		for _, kind := range []string{"workflow", "form", "skill"} {
			id := state.RootModule().Resources["serval_"+kind+".test"].Primary.ID
			if ids[kind] == "" {
				ids[kind] = id
			} else if ids[kind] != id {
				return fmt.Errorf("%s identity changed: %s -> %s", kind, ids[kind], id)
			}
		}
		return nil
	}
	updates := resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
		plancheck.ExpectResourceAction("serval_workflow.test", plancheck.ResourceActionUpdate),
		plancheck.ExpectResourceAction("serval_form.test", plancheck.ResourceActionUpdate),
		plancheck.ExpectResourceAction("serval_skill.test", plancheck.ResourceActionUpdate),
	}, PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}
	steps := []resource.TestStep{
		{Config: initial, Check: resource.ComposeTestCheckFunc(identity,
			resource.TestCheckResourceAttr("serval_skill.test", "skill_type", "SKILL_TYPE_HELP_DESK"),
			resource.TestCheckResourceAttr("serval_skill.test", "channel_filter.channels.#", "2"),
			resource.TestCheckResourceAttr("serval_workflow.test", "approval_procedure_id", "00000000-0000-4000-8000-000000000105"),
			resource.TestCheckResourceAttr("serval_form.test", "description", "Initial form description"),
		), ConfigPlanChecks: emptyPlans()},
		{PreConfig: fixture.reverseChannels, Config: initial, Check: identity, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
		{Config: updated, Check: resource.ComposeTestCheckFunc(identity,
			resource.TestCheckNoResourceAttr("serval_workflow.test", "approval_procedure_id"),
			resource.TestCheckResourceAttr("serval_workflow.test", "show_in_service_catalog", "false"),
			resource.TestCheckResourceAttr("serval_workflow.test", "require_form_confirmation", "false"),
			resource.TestCheckResourceAttr("serval_workflow.test", "service_catalog_description", ""),
			resource.TestCheckResourceAttr("serval_form.test", "description", ""),
			resource.TestCheckResourceAttr("serval_skill.test", "channel_filter.channels.#", "0"),
			resource.TestCheckResourceAttr("serval_skill.test", "should_always_use", "false"),
		), ConfigPlanChecks: emptyPlans()},
		{PreConfig: fixture.editDrafts, Config: updated, Check: identity, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
		{PreConfig: fixture.editPublished, Config: updated, Check: identity, ConfigPlanChecks: updates},
		{PreConfig: fixture.unpublish, Config: updated, Check: identity, ConfigPlanChecks: updates},
		{PreConfig: func() { fixture.setReadFailure("workflows", 0, true) }, Config: updated, PlanOnly: true, ExpectError: regexp.MustCompile(`configured view envelope`)},
		{PreConfig: func() {
			fixture.setReadFailure("workflows", 0, false)
			fixture.setReadFailure("forms", http.StatusInternalServerError, false)
		}, Config: updated, PlanOnly: true, ExpectError: regexp.MustCompile(`500`)},
		{PreConfig: func() { fixture.setReadFailure("forms", 0, false) }, Config: updated, Check: identity, ConfigPlanChecks: emptyPlans()},
	}
	for _, kind := range []string{"workflow", "form", "skill"} {
		steps = append(steps, resource.TestStep{ResourceName: "serval_" + kind + ".test", ImportState: true, ImportStateVerify: true})
	}
	steps = append(steps, resource.TestStep{
		PreConfig: fixture.deleteExternally, Config: updated,
		ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
			plancheck.ExpectResourceAction("serval_workflow.test", plancheck.ResourceActionCreate),
			plancheck.ExpectResourceAction("serval_form.test", plancheck.ResourceActionCreate),
			plancheck.ExpectResourceAction("serval_skill.test", plancheck.ResourceActionCreate),
		}, PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
		Check: func(state *terraform.State) error {
			for kind, id := range ids {
				if state.RootModule().Resources["serval_"+kind+".test"].Primary.ID == id {
					return fmt.Errorf("deleted %s was not recreated", kind)
				}
			}
			return nil
		},
	})
	resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed, Steps: steps})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	for _, kind := range []string{"workflows", "forms", "skills"} {
		if fixture.creates[kind] != 2 || fixture.updates[kind] != 3 || fixture.deletes[kind] != 1 {
			t.Errorf("%s: creates=%d updates=%d deletes=%d", kind, fixture.creates[kind], fixture.updates[kind], fixture.deletes[kind])
		}
	}
	if len(fixture.unexpected) != 0 {
		t.Fatalf("unexpected API requests: %v", fixture.unexpected)
	}
	for _, write := range fixture.writes {
		if write.kind == "skills" && write.method == http.MethodPost {
			if _, present := write.body["skillType"]; present {
				t.Fatal("omitted skill type must let the API choose the help-desk default")
			}
		}
	}
}

func publishedConfig(baseURL string, updated bool) string {
	name := "Initial"
	workflowFields := `approval_procedure_id = "00000000-0000-4000-8000-000000000105"
  require_form_confirmation = true
  show_in_service_catalog = true
  service_catalog_description = "Request the workflow"`
	formFields := `description = "Initial form description"`
	skillFields := `should_always_use = true
  channel_filter = { channels = ["AGENT_CHANNEL_CHAT", "AGENT_CHANNEL_VOICE"] }`
	if updated {
		name, workflowFields, formFields, skillFields = "Updated", "", "", ""
	}
	return providerConfig(baseURL, false) + fmt.Sprintf(`
resource "serval_workflow" "test" {
  workspace_id = "00000000-0000-4000-8000-000000000110"
  name = %q
  description = %q
  content = %q
  %s
}
resource "serval_form" "test" {
  workspace_id = "00000000-0000-4000-8000-000000000110"
  name = %q
  content = %q
  %s
}
resource "serval_skill" "test" {
  workspace_id = "00000000-0000-4000-8000-000000000110"
  name = %q
  description = %q
  content = %q
  %s
}
`, name+" workflow", name+" workflow description", "export const greeting = "+fmt.Sprintf("%q", name)+";\n", workflowFields,
		name+" form", `import { view, Form } from "serval/forms"; export const main = view({ fn: () => <Form name="`+name+` laptop request" /> });`, formFields,
		name+" skill", name+" skill description", "# "+name+" skill\nAsk the requester for their device model.", skillFields)
}

type publishedObject struct {
	ordinary  map[string]any
	published map[string]any
}

type publishedWrite struct {
	kind   string
	method string
	body   map[string]any
}

type publishedFixture struct {
	mu                                  sync.Mutex
	server                              *httptest.Server
	nextID                              int
	objects                             map[string]map[string]*publishedObject
	creates, updates, deletes, statuses map[string]int
	missingWrappers                     map[string]bool
	allowDrafts                         bool
	missingReadData, malformedReadData  map[string]bool
	malformedCreates                    map[string]bool
	failReadAfterCreate                 map[string]bool
	readFailuresRemaining               map[string]int
	unexpected                          []string
	writes                              []publishedWrite
}

func newPublishedFixture(t *testing.T) *publishedFixture {
	t.Helper()
	f := &publishedFixture{
		objects: map[string]map[string]*publishedObject{"workflows": {}, "forms": {}, "skills": {}},
		creates: map[string]int{}, updates: map[string]int{}, deletes: map[string]int{}, statuses: map[string]int{}, missingWrappers: map[string]bool{},
		missingReadData: map[string]bool{}, malformedReadData: map[string]bool{}, malformedCreates: map[string]bool{},
		failReadAfterCreate: map[string]bool{}, readFailuresRemaining: map[string]int{},
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	t.Cleanup(f.server.Close)
	return f
}

func (f *publishedFixture) serveHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v2/"), "/")
	if !strings.HasPrefix(r.URL.Path, "/v2/") || len(parts) > 2 || f.objects[parts[0]] == nil || r.Header.Get("Authorization") != "Bearer test-token" {
		f.reject(w, r, "unexpected route or authorization")
		return
	}
	kind, id := parts[0], ""
	if len(parts) == 2 {
		id = parts[1]
	}
	query := ""
	if r.Method == http.MethodGet {
		query = "includePublished=true"
	}
	if r.URL.Query().Encode() != query {
		f.reject(w, r, "unexpected query; expected "+query)
		return
	}
	object := f.objects[kind][id]
	if r.Method != http.MethodPost && object == nil {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"object not found"}`))
		return
	}
	switch r.Method {
	case http.MethodGet:
		if f.readFailuresRemaining[kind] > 0 {
			f.readFailuresRemaining[kind]--
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"read temporarily forbidden"}`))
			return
		}
		if status := f.statuses[kind]; status != 0 {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"failed to load published configuration"}`))
			return
		}
	case http.MethodPost, http.MethodPut:
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			f.reject(w, r, err.Error())
			return
		}
		publish, hasPublish := body["isPublished"].(bool)
		if !hasPublish || (!publish && !f.allowDrafts) {
			f.reject(w, r, "Terraform writes must publish")
			return
		}
		if _, included := body["id"]; included {
			f.reject(w, r, "path ID must not be sent in the body")
			return
		}
		for _, field := range []string{"name", "content"} {
			if body[field] == nil || body[field] == "" {
				f.reject(w, r, field+" must not be empty")
				return
			}
		}
		if kind != "forms" && (body["description"] == nil || body["description"] == "") {
			f.reject(w, r, "description must not be empty")
			return
		}
		f.writes = append(f.writes, publishedWrite{kind: kind, method: r.Method, body: clonePublishedMap(body)})
		if kind == "skills" {
			skillType := "SKILL_TYPE_HELP_DESK"
			if r.Method == http.MethodPost {
				if requested, ok := body["skillType"].(string); ok {
					skillType = requested
				}
			} else {
				skillType, _ = object.ordinary["skillType"].(string)
				if _, present := body["skillType"]; present {
					f.reject(w, r, "skillType is only accepted on create")
					return
				}
			}
			if filter, ok := body["channelFilter"].(map[string]any); ok && skillType == "SKILL_TYPE_CATALYST" {
				if channels, ok := filter["channels"].([]any); ok && len(channels) > 0 {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte(`{"message":"Catalyst skills do not support restricted channel filters"}`))
					return
				}
			}
		}
		if r.Method == http.MethodPost {
			if id != "" {
				f.reject(w, r, "create must not include an ID")
				return
			}
			f.nextID++
			id = fmt.Sprintf("00000000-0000-4000-8000-%012d", f.nextID)
			object = &publishedObject{ordinary: map[string]any{"id": id, "teamId": body["teamId"], "name": "", "description": "", "content": "", "isPublished": true, "isEnabled": true, "disabled": false, "hasUnpublishedChanges": false}}
			switch kind {
			case "workflows":
				object.ordinary["scopedId"], object.ordinary["requireFormConfirmation"], object.ordinary["showInServiceCatalog"], object.ordinary["serviceCatalogDescription"] = "wf_abcdefghijklmnopqrstuv", false, false, ""
				object.ordinary["package"], object.ordinary["approvalProcedureId"], object.ordinary["isEnabled"] = "", nil, true
			case "forms":
				object.ordinary["scopedId"], object.ordinary["workflowIds"], object.ordinary["isEnabled"] = "form_abcdefghijklmnopqrstuv", []any{}, true
				copyCatalogFields(object.ordinary, body, "scopedId")
			case "skills":
				object.ordinary["scopedId"], object.ordinary["skillType"], object.ordinary["shouldAlwaysUse"], object.ordinary["channelFilter"] = "skill_abcdefghijklmnopqrstuv", "SKILL_TYPE_HELP_DESK", false, map[string]any{"channels": []any{}}
				copyCatalogFields(object.ordinary, body, "skillType")
			}
			f.objects[kind][id] = object
			f.creates[kind]++
			if f.failReadAfterCreate[kind] {
				f.readFailuresRemaining[kind]++
			}
		} else {
			f.updates[kind]++
		}
		copyCatalogFields(object.ordinary, body, "name", "description", "content")
		if disabled, present := body["disabled"].(bool); present {
			object.ordinary["disabled"], object.ordinary["isEnabled"] = disabled, !disabled
		}
		switch kind {
		case "workflows":
			copyCatalogFields(object.ordinary, body, "requireFormConfirmation", "showInServiceCatalog", "serviceCatalogDescription", "package")
			copyCatalogNullableStrings(object.ordinary, body, "approvalProcedureId")
		case "forms":
			copyCatalogFields(object.ordinary, body, "isEnabled")
		case "skills":
			copyCatalogFields(object.ordinary, body, "shouldAlwaysUse")
			if filter, ok := body["channelFilter"].(map[string]any); ok {
				channels, ok := filter["channels"].([]any)
				if !ok {
					channels = []any{}
				}
				object.ordinary["channelFilter"] = map[string]any{"channels": channels}
			}
		}
		object.ordinary["isPublished"] = publish || object.published != nil
		object.ordinary["hasUnpublishedChanges"] = !publish && object.published != nil
		if publish {
			object.published = clonePublishedMap(object.ordinary)
		}
	case http.MethodDelete:
		delete(f.objects[kind], id)
		f.deletes[kind]++
		_, _ = w.Write([]byte(`{}`))
		return
	default:
		f.reject(w, r, "unsupported HTTP method")
		return
	}
	envelope := map[string]any{"data": object.ordinary}
	if r.Method == http.MethodPost && f.malformedCreates[kind] {
		envelope["data"] = map[string]any{"id": id, "name": []any{"wrong shape"}}
	}
	if r.Method == http.MethodGet && f.missingReadData[kind] {
		delete(envelope, "data")
	}
	if r.Method == http.MethodGet && f.malformedReadData[kind] {
		envelope["data"] = []any{"wrong shape"}
	}
	if r.Method == http.MethodGet && !f.missingWrappers[kind] {
		wrapper := map[string]any{}
		if object.published != nil {
			wrapper["data"] = object.published
		}
		envelope["publishedConfiguration"] = wrapper
	}
	_ = json.NewEncoder(w).Encode(envelope)
}

func clonePublishedMap(input map[string]any) map[string]any {
	data, err := json.Marshal(input)
	if err != nil {
		panic(err)
	}
	var output map[string]any
	if err := json.Unmarshal(data, &output); err != nil {
		panic(err)
	}
	return output
}

func (f *publishedFixture) reverseChannels() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, object := range f.objects["skills"] {
		for _, view := range []map[string]any{object.ordinary, object.published} {
			slices.Reverse(view["channelFilter"].(map[string]any)["channels"].([]any))
		}
	}
}

func (f *publishedFixture) editDrafts() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, objects := range f.objects {
		for _, object := range objects {
			object.ordinary["name"], object.ordinary["description"], object.ordinary["content"], object.ordinary["hasUnpublishedChanges"] = "UI draft name", "UI draft description", "unfinished UI draft content", true
		}
	}
}

func (f *publishedFixture) editPublished() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, objects := range f.objects {
		for _, object := range objects {
			object.published["name"] = "Changed outside Terraform"
		}
	}
}

func (f *publishedFixture) unpublish() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, objects := range f.objects {
		for _, object := range objects {
			object.published = nil
			object.ordinary["isPublished"] = false
			object.ordinary["hasUnpublishedChanges"] = false
		}
	}
}

func (f *publishedFixture) setReadFailure(kind string, status int, missingWrapper bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statuses[kind], f.missingWrappers[kind] = status, missingWrapper
}

func (f *publishedFixture) deleteExternally() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, kind := range []string{"workflows", "forms", "skills"} {
		f.objects[kind] = map[string]*publishedObject{}
	}
}

func (f *publishedFixture) reject(w http.ResponseWriter, r *http.Request, reason string) {
	f.unexpected = append(f.unexpected, r.Method+" "+r.URL.String()+": "+reason)
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(map[string]any{"message": reason})
}

func (f *publishedFixture) checkDestroyed(_ *terraform.State) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for kind, objects := range f.objects {
		if len(objects) != 0 {
			return fmt.Errorf("%s leaked %d objects", kind, len(objects))
		}
	}
	return nil
}
