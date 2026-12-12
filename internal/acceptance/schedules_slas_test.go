package acceptance_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const scheduleAddress = "serval_schedule.test"
const slaAddress = "serval_sla_definition.test"

func scheduleSLAConfig(workspace, name string, clear bool) string {
	schedule := fmt.Sprintf(`
resource "serval_schedule" "test" {
 workspace_id = %q
 name = %q
}
data "serval_schedule" "test" { id = serval_schedule.test.id }
data "serval_schedules" "test" {
 workspace_id = %q
 depends_on = [serval_schedule.test]
}
`, workspace, name, workspace)
	policy := `
 use_calendar_time = false
 schedule_id = serval_schedule.test.id
 attachment_criteria = [{type = "ticket_escalated"}]
 pause_conditions = [{condition_rule = {type = "waiting_on_reply"}, priority = 7}, {condition_rule = {type = "ticket_status", op = "equals", value = "Waiting"}, priority = 1}]
 stop_conditions = [{condition_rule = {type = "ticket_status", op = "equals", value = "Done"}}]
 policy_group = "terraform-test"
`
	if clear {
		schedule = fmt.Sprintf(`
resource "serval_schedule" "test" {
 workspace_id = %q
 name = %q
 timezone = "America/New_York"
 timezone_source = "SCHEDULE_TIMEZONE_SOURCE_REQUESTER"
 weekly_hours = {monday = [{start = "10:00",end = "15:00"}], tuesday = [], wednesday = [], thursday = [], friday = [], saturday = [], sunday = []}
 respected_holiday_window_ids = []
}
data "serval_schedule" "test" { id = serval_schedule.test.id }
data "serval_schedules" "test" {
 workspace_id = %q
 depends_on = [serval_schedule.test]
}
`, workspace, name, workspace)
		policy = `
 use_calendar_time = true
 attachment_criteria = []
 pause_conditions = []
 stop_conditions = []
 action_definitions = []
 archived = true
`
	}
	return schedule + fmt.Sprintf(`
resource "serval_sla_definition" "test" {
 workspace_id = %q
 name = %q
 target_duration_seconds = 3600
 %s
}
data "serval_sla_definition" "test" { id = serval_sla_definition.test.id }
data "serval_sla_definitions" "test" {
 workspace_id = %q
 include_archived = true
 depends_on = [serval_sla_definition.test]
}
`, workspace, name, policy, workspace)
}

func TestTerraformSchedulesAndSLAs(t *testing.T) {
	terraformExecutable(t)
	f := newScheduleSLAFixture(t)
	config := func(name string, clear bool) string {
		result := providerConfig(f.server.URL, false) + scheduleSLAConfig("workspace-1", name, clear)
		if !clear {
			result = strings.Replace(result, `policy_group = "terraform-test"`, `policy_group = "terraform-test"
 action_definitions = [{workflow_id = "00000000-0000-4000-8000-000000000303", offset_seconds = -60}, {workflow_id = "00000000-0000-4000-8000-000000000303", offset_seconds = -60}, {workflow_id = "00000000-0000-4000-8000-000000000303", offset_seconds = 60}]`, 1)
		}
		return result
	}
	var scheduleID, slaID string
	capture := func(s *terraform.State) error {
		scheduleID = s.RootModule().Resources[scheduleAddress].Primary.ID
		slaID = s.RootModule().Resources[slaAddress].Primary.ID
		return nil
	}
	same := func(s *terraform.State) error {
		if s.RootModule().Resources[scheduleAddress].Primary.ID != scheduleID || s.RootModule().Resources[slaAddress].Primary.ID != slaID {
			return fmt.Errorf("update changed resource identity")
		}
		return nil
	}
	resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.destroyed, Steps: []resource.TestStep{
		{Config: config("Initial", false), ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(capture,
			resource.TestCheckResourceAttr(scheduleAddress, "timezone", "UTC"),
			resource.TestCheckResourceAttr(scheduleAddress, "weekly_hours.monday.0.start", "09:00"),
			resource.TestCheckResourceAttr(slaAddress, "pause_conditions.0.priority", "7"),
			resource.TestCheckResourceAttr(slaAddress, "action_definitions.#", "3"),
			resource.TestCheckResourceAttr(slaAddress, "action_definitions.0.offset_seconds", "-60"),
			resource.TestCheckResourceAttr(slaAddress, "action_definitions.1.offset_seconds", "-60"),
			resource.TestCheckResourceAttr(slaAddress, "pause_conditions.0.resume_policy", "condition_no_longer_matches"),
			resource.TestCheckResourceAttr("data.serval_schedules.test", "items.#", "1"),
			resource.TestCheckResourceAttr("data.serval_sla_definitions.test", "items.#", "1"),
		)},
		{ResourceName: scheduleAddress, ImportState: true, ImportStateVerify: true},
		{ResourceName: slaAddress, ImportState: true, ImportStateVerify: true},
		{Config: strings.Replace(config("Reordered", false), "offset_seconds = -60", "offset_seconds = 60", 1), ConfigPlanChecks: emptyPlans(), Check: resource.TestCheckResourceAttr(slaAddress, "action_definitions.0.offset_seconds", "60")},
		{Config: config("Initial", false), ConfigPlanChecks: emptyPlans()},
		{Config: strings.Replace(config("Unmanaged criteria", false), ` attachment_criteria = [{type = "ticket_escalated"}]`, "", 1), ConfigPlanChecks: emptyPlans(), Check: resource.TestCheckResourceAttr(slaAddress, "attachment_criteria.#", "1")},
		{PreConfig: func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.objects[slaID]["attachmentCriteria"] = []any{map[string]any{"type": "ticket_status", "op": "equals", "value": "Done"}}
		}, Config: strings.Replace(config("Unmanaged criteria", false), ` attachment_criteria = [{type = "ticket_escalated"}]`, "", 1), ConfigPlanChecks: emptyPlans(), Check: resource.TestCheckResourceAttr(slaAddress, "attachment_criteria.0.type", "ticket_status")},
		{PreConfig: func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			rows := f.objects[slaID]["actionDefinitions"].([]any)
			rows[0], rows[len(rows)-1] = rows[len(rows)-1], rows[0]
		}, Config: strings.Replace(config("Unmanaged criteria", false), ` attachment_criteria = [{type = "ticket_escalated"}]`, "", 1), PlanOnly: true},
		{Config: config("Initial", false), ConfigPlanChecks: emptyPlans()},
		{PreConfig: func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.objects[slaID]["actionDefinitions"] = append(f.objects[slaID]["actionDefinitions"].([]any), map[string]any{"id": "external-action", "slaDefinitionId": slaID, "workflowId": "00000000-0000-4000-8000-000000000303", "offsetSeconds": float64(999), "createdAt": "2026-01-01T00:00:00Z", "updatedAt": "2026-01-01T00:00:00Z"})
		}, Config: config("Initial", false), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(slaAddress, plancheck.ResourceActionUpdate)}, PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}, Check: resource.TestCheckResourceAttr(slaAddress, "action_definitions.#", "3")},
		{Config: config("Updated", true), ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(same,
			resource.TestCheckResourceAttr(slaAddress, "schedule_id", ""),
			resource.TestCheckNoResourceAttr(slaAddress, "policy_group"),
			resource.TestCheckResourceAttr(slaAddress, "attachment_criteria.#", "0"),
			resource.TestCheckResourceAttr(slaAddress, "pause_conditions.#", "0"),
			resource.TestCheckResourceAttr(slaAddress, "stop_conditions.#", "0"),
			resource.TestCheckResourceAttr(slaAddress, "archived", "true"),
			resource.TestCheckResourceAttr(scheduleAddress, "weekly_hours.tuesday.#", "0"),
		)},
		{ResourceName: scheduleAddress, ImportState: true, ImportStateVerify: true},
		{ResourceName: slaAddress, ImportState: true, ImportStateVerify: true},
		{PreConfig: func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			f.objects[scheduleID]["name"] = "Drift"
			f.objects[slaID]["name"] = "Drift"
		}, Config: config("Updated", true), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(scheduleAddress, plancheck.ResourceActionUpdate), plancheck.ExpectResourceAction(slaAddress, plancheck.ResourceActionUpdate)}, PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
		{Config: strings.Replace(config("Reset", true), `weekly_hours = {monday = [{start = "10:00",end = "15:00"}], tuesday = [], wednesday = [], thursday = [], friday = [], saturday = [], sunday = []}`, `weekly_hours = null`, 1), ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(resource.TestCheckResourceAttr(scheduleAddress, "weekly_hours.monday.0.start", "09:00"), resource.TestCheckResourceAttr(scheduleAddress, "weekly_hours.tuesday.0.start", "09:00"))},
		{Config: strings.ReplaceAll(config("Replacement", true), "workspace-1", "workspace-2"), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(slaAddress, plancheck.ResourceActionReplace)}, PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}, Check: func(s *terraform.State) error {
			if s.RootModule().Resources[slaAddress].Primary.ID == slaID {
				return fmt.Errorf("workspace change did not replace SLA")
			}
			return nil
		}},
	}})
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.clearedSchedule || !f.clearedCriteria {
		t.Fatal("explicit API clear flags were not exercised")
	}
}

func TestTerraformScheduleSLANormalizedInputs(t *testing.T) {
	terraformExecutable(t)
	for _, test := range []struct{ name, old, replacement, want string }{
		{"empty timezone", `name = "Invalid"`, "name = \"Invalid\"\n timezone = \"\"", `input\s+cannot be empty`},
		{"empty schedule scoped ID", `name = "Invalid"`, "name = \"Invalid\"\n scoped_id = \"\"", `input\s+cannot be empty`},
		{"empty SLA scoped ID", "target_duration_seconds = 3600", "target_duration_seconds = 3600\n scoped_id = \"\"", `input\s+cannot be empty`},
		{"empty policy group", `policy_group = "terraform-test"`, `policy_group = ""`, "Invalid Attribute Value"},
		{"padded policy group", `policy_group = "terraform-test"`, `policy_group = " padded "`, "Invalid Attribute Value"},
		{"unicode policy group", `policy_group = "terraform-test"`, `policy_group = "\u00a0padded"`, "Invalid Attribute Value"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newScheduleSLAFixture(t)
			config := providerConfig(f.server.URL, false) + strings.Replace(scheduleSLAConfig("workspace-1", "Invalid", false), test.old, test.replacement, 1)
			resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), Steps: []resource.TestStep{{Config: config, ExpectError: regexp.MustCompile(test.want)}}})
		})
	}
}

func TestTerraformSLAOmittedCollections(t *testing.T) {
	terraformExecutable(t)
	f := newScheduleSLAFixture(t)
	config := func(name string) string {
		return providerConfig(f.server.URL, false) + fmt.Sprintf(`
resource "serval_sla_definition" "test" {
 workspace_id = "workspace-1"
 name = %q
 target_duration_seconds = 3600
 use_calendar_time = true
}`, name)
	}
	resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.destroyed, Steps: []resource.TestStep{
		{Config: config("Minimal"), ConfigPlanChecks: emptyPlans()},
		{ResourceName: slaAddress, ImportState: true, ImportStateVerify: true},
		{Config: config("Renamed"), ConfigPlanChecks: emptyPlans()},
	}})
}

type scheduleSLAFixture struct {
	server                           *httptest.Server
	mu                               sync.Mutex
	objects                          map[string]map[string]any
	kinds                            map[string]string
	sequence                         int
	updates                          int
	actionSequence                   int
	clearedSchedule, clearedCriteria bool
}

func newScheduleSLAFixture(t *testing.T) *scheduleSLAFixture {
	f := &scheduleSLAFixture{objects: map[string]map[string]any{}, kinds: map[string]string{}}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}
func (f *scheduleSLAFixture) destroyed(*terraform.State) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.objects) != 0 {
		return fmt.Errorf("objects remain: %d", len(f.objects))
	}
	return nil
}
func (f *scheduleSLAFixture) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	kind, id, workspace := "", "", ""
	if len(parts) == 4 && parts[1] == "teams" {
		workspace, kind = parts[2], parts[3]
	} else if len(parts) == 3 {
		kind, id = parts[1], parts[2]
	}
	if kind != "schedules" && kind != "sla-definitions" {
		http.Error(w, "unexpected route "+r.URL.Path, 500)
		return
	}
	if r.Method == http.MethodGet && id == "" {
		values := []any{}
		for key, obj := range f.objects {
			if f.kinds[key] == kind && obj["teamId"] == workspace {
				values = append(values, obj)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": values})
		return
	}
	if r.Method == http.MethodDelete {
		if kind == "schedules" {
			for _, obj := range f.objects {
				if obj["scheduleId"] == id {
					http.Error(w, "schedule in use", 409)
					return
				}
			}
		}
		delete(f.objects, id)
		delete(f.kinds, id)
		_ = json.NewEncoder(w).Encode(map[string]any{})
		return
	}
	obj := f.objects[id]
	if r.Method == http.MethodGet {
		if obj == nil {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": obj})
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	legacyFields := []string{"clearSchedule", "clearAttachmentCriteria"}
	if kind == "sla-definitions" && r.Method != http.MethodPost {
		legacyFields = append(legacyFields, "scheduleId", "attachmentCriteria")
	}
	for _, legacyField := range legacyFields {
		if _, sent := body[legacyField]; sent {
			http.Error(w, "provider must use the presence-aware update wrappers", 400)
			return
		}
	}
	if r.Method == http.MethodPost {
		f.sequence++
		id = fmt.Sprintf("00000000-0000-4000-8000-%012d", f.sequence)
		obj = map[string]any{"id": id, "teamId": workspace, "scopedId": fmt.Sprintf("fixture_%d", f.sequence), "createdAt": "2026-12-10T12:00:00Z", "updatedAt": "2026-12-10T12:00:00Z"}
		if kind == "schedules" {
			weekly := map[string]any{}
			for _, day := range []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"} {
				hours := []any{}
				if day != "saturday" && day != "sunday" {
					hours = append(hours, map[string]any{"start": "09:00", "end": "17:00"})
				}
				weekly[day] = hours
			}
			obj["timezone"], obj["kind"], obj["timezoneSource"], obj["weeklyHours"], obj["respectedHolidayWindowIds"] = "UTC", "SCHEDULE_KIND_WORK_HOURS", "SCHEDULE_TIMEZONE_SOURCE_FIXED", weekly, []any{}
		} else {
			obj["description"], obj["archived"], obj["metric"], obj["startingPoint"], obj["useAssignedGroupSchedule"] = "", false, "SLA_METRIC_RESOLUTION", "SLA_STARTING_POINT_FROM_ATTACHMENT", false
			for _, key := range []string{"pauseConditions", "stopConditions", "conditions", "actionDefinitions", "attachmentCriteria"} {
				obj[key] = []any{}
			}
		}
		f.objects[id], f.kinds[id] = obj, kind
	} else if obj == nil {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPut {
		f.updates++
		obj["updatedAt"] = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC).Add(time.Duration(f.updates) * time.Second).Format(time.RFC3339)
	}
	for key, value := range body {
		switch key {
		case "schedule":
			if value == nil {
				continue
			}
			scheduleID, _ := value.(map[string]any)["id"].(string)
			obj["scheduleId"] = scheduleID
			f.clearedSchedule = f.clearedSchedule || scheduleID == ""
		case "attachmentCriteriaUpdate":
			if value == nil {
				continue
			}
			rules, _ := value.(map[string]any)["rules"].([]any)
			if rules == nil {
				rules = []any{}
			}
			obj["attachmentCriteria"] = rules
			f.clearedCriteria = f.clearedCriteria || len(rules) == 0
		case "policyGroup":
			if value == "" {
				delete(obj, key)
			} else {
				obj[key] = value
			}
		case "archived":
			if value == true && obj[key] != true {
				obj["archivedAt"] = obj["updatedAt"]
			} else if value != true {
				delete(obj, "archivedAt")
			}
			obj[key] = value
		case "respectedHolidayWindowIds":
			if wrapper, ok := value.(map[string]any); ok {
				obj[key] = wrapper["ids"]
			} else {
				obj[key] = value
			}
		case "pauseConditions", "stopConditions":
			rows := value.(map[string]any)["conditions"].([]any)
			for i, row := range rows {
				child := row.(map[string]any)
				child["id"] = fmt.Sprintf("%s-%s-%d", id, key, i)
				child["slaDefinitionId"] = id
				if key == "pauseConditions" {
					child["conditionType"] = "SLA_CONDITION_TYPE_PAUSE"
				} else {
					child["conditionType"] = "SLA_CONDITION_TYPE_STOP"
				}
			}
			obj[key] = rows
		case "actionDefinitions":
			rows := value.(map[string]any)["actions"].([]any)
			available := map[string][]map[string]any{}
			for _, row := range obj[key].([]any) {
				child := row.(map[string]any)
				key := fmt.Sprintf("%s/%v", child["workflowId"], child["offsetSeconds"])
				available[key] = append(available[key], child)
			}
			for i, row := range rows {
				child := row.(map[string]any)
				key := fmt.Sprintf("%s/%v", child["workflowId"], child["offsetSeconds"])
				if matches := available[key]; len(matches) > 0 {
					rows[i] = matches[0]
					available[key] = matches[1:]
					continue
				}
				f.actionSequence++
				child["id"] = fmt.Sprintf("%s-action-%d", id, f.actionSequence)
				child["slaDefinitionId"] = id
				child["createdAt"], child["updatedAt"] = obj["updatedAt"], obj["updatedAt"]
			}
			sort.SliceStable(rows, func(i, j int) bool {
				return rows[i].(map[string]any)["offsetSeconds"].(float64) < rows[j].(map[string]any)["offsetSeconds"].(float64)
			})
			obj[key] = rows
		default:
			obj[key] = value
		}
	}
	if kind == "sla-definitions" {
		obj["conditions"] = append(append([]any{}, obj["pauseConditions"].([]any)...), obj["stopConditions"].([]any)...)
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": obj})
}

func TestTerraformSLATaintedReplacement(t *testing.T) {
	terraformExecutable(t)
	f := newScheduleSLAFixture(t)
	config := providerConfig(f.server.URL, false) + `resource "serval_sla_definition" "test" {
 workspace_id = "workspace-1"
 name = "Replace explicitly"
 target_duration_seconds = 3600
 use_calendar_time = true
}`
	var prior string
	resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: f.destroyed, Steps: []resource.TestStep{
		{Config: config, ConfigPlanChecks: emptyPlans(), Check: func(s *terraform.State) error { prior = s.RootModule().Resources[slaAddress].Primary.ID; return nil }},
		{Config: config, Taint: []string{slaAddress}, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(slaAddress, plancheck.ResourceActionReplace)}, PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}, Check: func(s *terraform.State) error {
			if s.RootModule().Resources[slaAddress].Primary.ID == prior {
				return fmt.Errorf("taint did not replace SLA")
			}
			return nil
		}},
	}})
}
