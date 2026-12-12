package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient"
	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func scheduleSLALiveClient(t *testing.T) (*apiclient.Client, string) {
	t.Helper()
	if os.Getenv("SERVAL_TEST_LIVE") != "1" || os.Getenv("TF_ACC") != "1" {
		t.Skip("live tests require SERVAL_TEST_LIVE=1 and TF_ACC=1")
	}
	terraformExecutable(t)
	base := requiredLiveEnv(t, "SERVAL_TEST_BASE_URL")
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme != "https" || !strings.HasSuffix(parsed.Hostname(), ".devcloud.servaldev.com") {
		t.Fatal("live tests require an HTTPS dev-cloud deployment")
	}
	config := apiclient.Config{BaseURL: base, ClientID: requiredLiveEnv(t, "SERVAL_TEST_CLIENT_ID"), ClientSecret: requiredLiveEnv(t, "SERVAL_TEST_CLIENT_SECRET")}
	client, err := apiclient.New(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SERVAL_BASE_URL", base)
	t.Setenv("SERVAL_BEARER_TOKEN", "")
	t.Setenv("SERVAL_CLIENT_ID", config.ClientID)
	t.Setenv("SERVAL_CLIENT_SECRET", config.ClientSecret)
	return client, requiredLiveEnv(t, "SERVAL_TEST_WORKSPACE_ID")
}

func TestAccLiveSLADeletionRecovery(t *testing.T) {
	client, workspace := scheduleSLALiveClient(t)
	config := fmt.Sprintf(`provider "serval" {}
resource "serval_sla_definition" "test" {
 workspace_id = %q
 name = %q
 target_duration_seconds = 3600
 use_calendar_time = true
}`, workspace, fmt.Sprintf("Terraform deletion recovery %d", time.Now().UnixNano()))
	var id, deletedID string
	resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: factories(), CheckDestroy: func(*terraform.State) error {
		response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetSlaDefinition(context.Background(), id)
		if err != nil {
			return err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusNotFound {
			return fmt.Errorf("authorized deleted SLA GET returned HTTP %d", response.StatusCode)
		}
		return nil
	}, Steps: []resource.TestStep{
		{Config: config, ConfigPlanChecks: emptyPlans(), Check: func(s *terraform.State) error { id = s.RootModule().Resources[slaAddress].Primary.ID; return nil }},
		{PreConfig: func() {
			deletedID = id
			response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteSlaDefinition(context.Background(), id)
			checkLiveMutation(t, response, err)
			response, err = client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteSlaDefinition(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			response.Body.Close()
			if response.StatusCode != http.StatusNotFound && (response.StatusCode < 200 || response.StatusCode >= 300) {
				t.Fatalf("repeated SLA DELETE returned HTTP %d", response.StatusCode)
			}
			t.Logf("repeated SLA DELETE returned HTTP %d", response.StatusCode)
			response, err = client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetSlaDefinition(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusNotFound {
				t.Fatalf("external deletion requires authorized GET 404, got %d", response.StatusCode)
			}
		}, Config: config, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(slaAddress, plancheck.ResourceActionCreate)}, PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}, Check: func(s *terraform.State) error {
			id = s.RootModule().Resources[slaAddress].Primary.ID
			if id == deletedID {
				return fmt.Errorf("external deletion did not produce a fresh SLA identity")
			}
			return nil
		}},
		{Config: config, PlanOnly: true},
	}})
}

func TestAccLiveSchedules(t *testing.T) {
	client, workspace := scheduleSLALiveClient(t)
	name := fmt.Sprintf("Terraform schedule %d", time.Now().UnixNano())
	holidayBody := fmt.Sprintf(`{"name":%q,"kind":"TIME_WINDOW_KIND_HOLIDAY","startsAt":"2030-01-01T00:00:00Z","endsAt":"2030-01-02T00:00:00Z","allDay":true}`, name+" holiday")
	response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateOneTimeWindowWithBody(context.Background(), workspace, "application/json", strings.NewReader(holidayBody))
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 200 {
		response.Body.Close()
		t.Fatalf("create holiday HTTP %d", response.StatusCode)
	}
	var holiday struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	err = json.NewDecoder(response.Body).Decode(&holiday)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteOneTimeWindow(context.Background(), holiday.Data.ID)
		checkLiveMutation(t, response, err)
	})
	config := func(name string, updated bool) string {
		fields := fmt.Sprintf(`respected_holiday_window_ids = [%q]`, holiday.Data.ID)
		if updated {
			fields = `timezone = "America/New_York"
   timezone_source = "SCHEDULE_TIMEZONE_SOURCE_REQUESTER"
   weekly_hours = {monday = [{start = "10:00",end = "15:00"}], tuesday = [], wednesday = [], thursday = [], friday = [], saturday = [], sunday = []}
   respected_holiday_window_ids = []`
		}
		return fmt.Sprintf(`provider "serval" {}
resource "serval_schedule" "test" {
 workspace_id = %q
 name = %q
 %s
}
data "serval_schedule" "test" { id = serval_schedule.test.id }
data "serval_schedules" "test" {
 workspace_id = %q
 depends_on = [serval_schedule.test]
}`, workspace, name, fields, workspace)
	}
	var id string
	resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: factories(), CheckDestroy: func(*terraform.State) error {
		response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetSchedule(context.Background(), id)
		if err != nil {
			return err
		}
		defer response.Body.Close()
		if response.StatusCode != 404 {
			return fmt.Errorf("schedule still exists (HTTP %d)", response.StatusCode)
		}
		return nil
	}, Steps: []resource.TestStep{
		{Config: config(name, false), ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(func(s *terraform.State) error { id = s.RootModule().Resources[scheduleAddress].Primary.ID; return nil }, resource.TestCheckResourceAttr(scheduleAddress, "timezone", "UTC"), resource.TestCheckResourceAttr(scheduleAddress, "respected_holiday_window_ids.#", "1"), resource.TestCheckResourceAttr(scheduleAddress, "weekly_hours.monday.0.start", "09:00"))},
		{ResourceName: scheduleAddress, ImportState: true, ImportStateVerify: true},
		{Config: config(name, false), PlanOnly: true},
		{Config: config(name+" updated", true), ConfigPlanChecks: emptyPlans(), Check: func(s *terraform.State) error {
			if s.RootModule().Resources[scheduleAddress].Primary.ID != id {
				return fmt.Errorf("schedule identity changed")
			}
			return nil
		}},
		{ResourceName: scheduleAddress, ImportState: true, ImportStateVerify: true},
		{PreConfig: func() {
			response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2UpdateScheduleWithBody(context.Background(), id, "application/json", strings.NewReader(`{"name":"External drift"}`))
			checkLiveMutation(t, response, err)
		}, Config: config(name+" updated", true), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(scheduleAddress, plancheck.ResourceActionUpdate)}, PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
		{Config: config(name+" updated", true), Check: func(*terraform.State) error {
			body, _ := json.Marshal(map[string]any{"name": name + " guard", "targetDurationSeconds": 3600, "useCalendarTime": false, "scheduleId": id})
			response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateSlaDefinitionWithBody(context.Background(), workspace, "application/json", strings.NewReader(string(body)))
			if err != nil {
				return err
			}
			defer response.Body.Close()
			if response.StatusCode != 200 {
				return fmt.Errorf("create schedule dependency HTTP %d", response.StatusCode)
			}
			var created struct {
				Data struct {
					ID string `json:"id"`
				} `json:"data"`
			}
			if err = json.NewDecoder(response.Body).Decode(&created); err != nil {
				return err
			}
			defer func() {
				response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteSlaDefinition(context.Background(), created.Data.ID)
				checkLiveMutation(t, response, err)
			}()
			deleted, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteSchedule(context.Background(), id)
			if err != nil {
				return err
			}
			defer deleted.Body.Close()
			if deleted.StatusCode != http.StatusConflict && deleted.StatusCode != http.StatusBadRequest && deleted.StatusCode != http.StatusPreconditionFailed {
				return fmt.Errorf("schedule dependency guard returned HTTP %d", deleted.StatusCode)
			}
			return nil
		}},
		{Config: strings.Replace(config(name+" reset", true), `weekly_hours = {monday = [{start = "10:00",end = "15:00"}], tuesday = [], wednesday = [], thursday = [], friday = [], saturday = [], sunday = []}`, `weekly_hours = null`, 1), ConfigPlanChecks: emptyPlans(), Check: resource.TestCheckResourceAttr(scheduleAddress, "weekly_hours.tuesday.0.start", "09:00")},
	}})
}

func TestAccLiveSchedulesAndSLAs(t *testing.T) {
	client, workspace := scheduleSLALiveClient(t)
	name := fmt.Sprintf("Terraform SLA %d", time.Now().UnixNano())
	workflowBody, err := json.Marshal(map[string]any{"teamId": workspace, "name": name + " action", "description": "Disposable Terraform SLA action fixture; never executed.", "content": "import { workflow } from \"serval/core\";\nexport const main = workflow({ fn: async () => ({ message: \"Terraform SLA test\" }) });\n", "isPublished": true})
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateWorkflowWithBody(context.Background(), "application/json", strings.NewReader(string(workflowBody)))
	if err != nil {
		t.Fatal(err)
	}
	if err = apiclient.CheckResponse(response); err != nil {
		response.Body.Close()
		t.Fatal(err)
	}
	var workflow struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	err = json.NewDecoder(response.Body).Decode(&workflow)
	response.Body.Close()
	if err != nil || workflow.Data.ID == "" {
		t.Fatalf("decode created workflow identity: %v", err)
	}
	t.Cleanup(func() {
		response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteWorkflow(context.Background(), workflow.Data.ID)
		checkLiveMutation(t, response, err)
	})
	withActions := func(config string, offset int) string {
		return strings.Replace(config, `policy_group = "terraform-test"`, fmt.Sprintf(`policy_group = "terraform-test"
 action_definitions = [{workflow_id = %q, offset_seconds = %d}, {workflow_id = %q, offset_seconds = %d}, {workflow_id = %q, offset_seconds = %d}]`, workflow.Data.ID, -offset, workflow.Data.ID, -offset, workflow.Data.ID, offset), 1)
	}
	initial := withActions(`provider "serval" {}`+scheduleSLAConfig(workspace, name, false), 60)
	omittedCriteria := strings.Replace(initial, ` attachment_criteria = [{type = "ticket_escalated"}]`, "", 1)
	unmanagedCriteria := strings.Replace(withActions(`provider "serval" {}`+scheduleSLAConfig(workspace, name+" unmanaged criteria", false), 60), ` attachment_criteria = [{type = "ticket_escalated"}]`, "", 1)
	targetUpdated := strings.Replace(unmanagedCriteria, "target_duration_seconds = 3600", "target_duration_seconds = 7200", 1)
	actionsUpdated := withActions(`provider "serval" {}`+scheduleSLAConfig(workspace, name, false), 120)
	actionsReordered := strings.Replace(actionsUpdated, "offset_seconds = -120", "offset_seconds = 120", 1)
	updated := `provider "serval" {}` + scheduleSLAConfig(workspace, name+" updated", true)
	var id, scheduleID string
	var initialAttributes map[string]string
	var lastUpdatedAt time.Time
	checkTimestamp := func(advanced bool) resource.TestCheckFunc {
		return func(s *terraform.State) error {
			attributes := s.RootModule().Resources[slaAddress].Primary.Attributes
			updatedAt, err := time.Parse(time.RFC3339Nano, attributes["updated_at"])
			if err != nil {
				return fmt.Errorf("parse SLA updated_at: %w", err)
			}
			if initialAttributes == nil {
				initialAttributes = maps.Clone(attributes)
			} else {
				if attributes["id"] != initialAttributes["id"] || attributes["created_at"] != initialAttributes["created_at"] {
					return fmt.Errorf("SLA update changed its identity or creation timestamp")
				}
				if advanced && !updatedAt.After(lastUpdatedAt) || !advanced && !updatedAt.Equal(lastUpdatedAt) {
					return fmt.Errorf("SLA updated_at changed from %s to %s; expected advancement: %t", lastUpdatedAt.Format(time.RFC3339Nano), updatedAt.Format(time.RFC3339Nano), advanced)
				}
			}
			lastUpdatedAt = updatedAt
			return nil
		}
	}
	unchangedChildren := func(s *terraform.State) error {
		attributes := s.RootModule().Resources[slaAddress].Primary.Attributes
		for key, value := range initialAttributes {
			if strings.HasSuffix(key, ".id") && (strings.HasPrefix(key, "action_definitions.") || strings.HasPrefix(key, "pause_conditions.") || strings.HasPrefix(key, "stop_conditions.")) && attributes[key] != value {
				return fmt.Errorf("unrelated SLA edit changed %s from %q to %q", key, value, attributes[key])
			}
		}
		return nil
	}
	newActionIDs := func(s *terraform.State) error {
		attributes := s.RootModule().Resources[slaAddress].Primary.Attributes
		oldIDs := map[string]bool{}
		for key, value := range initialAttributes {
			if strings.HasPrefix(key, "action_definitions.") && strings.HasSuffix(key, ".id") {
				oldIDs[value] = true
			}
		}
		newIDs := map[string]bool{}
		for index := range 3 {
			key := fmt.Sprintf("action_definitions.%d.id", index)
			if attributes[key] == "" || oldIDs[attributes[key]] || newIDs[attributes[key]] {
				return fmt.Errorf("changed SLA action tuple did not receive a fresh distinct identity at %s", key)
			}
			newIDs[attributes[key]] = true
		}
		return nil
	}
	recordServerUpdate := func(response *http.Response, err error) {
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if err := apiclient.CheckResponse(response); err != nil {
			t.Fatal(err)
		}
		var result struct {
			Data struct {
				UpdatedAt time.Time `json:"updatedAt"`
			} `json:"data"`
		}
		if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		if !result.Data.UpdatedAt.After(lastUpdatedAt) {
			t.Fatal("external SLA mutation did not advance updated_at")
		}
		lastUpdatedAt = result.Data.UpdatedAt
	}
	noChangePlans := emptyPlans()
	noChangePlans.PreApply = []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
	resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: factories(), CheckDestroy: func(*terraform.State) error {
		response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetSchedule(context.Background(), scheduleID)
		if err != nil {
			return err
		}
		response.Body.Close()
		if response.StatusCode != http.StatusNotFound {
			return fmt.Errorf("schedule still exists (HTTP %d)", response.StatusCode)
		}
		// Verify the complete authorized workspace collection, including archived
		// policies. The deletion-recovery case independently verifies GET 404.
		includeArchived := true
		response, err = client.PAPI.SvrelayPublicv2PublicAPIServiceV2ListSlaDefinitions(context.Background(), workspace, &papi.SvrelayPublicv2PublicAPIServiceV2ListSlaDefinitionsParams{IncludeArchived: &includeArchived})
		if err != nil {
			return err
		}
		defer response.Body.Close()
		if err := apiclient.CheckResponse(response); err != nil {
			return err
		}
		var definitions struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := json.NewDecoder(response.Body).Decode(&definitions); err != nil {
			return err
		}
		for _, definition := range definitions.Data {
			if definition.ID == id {
				return fmt.Errorf("SLA remains in its workspace after deletion")
			}
		}
		return nil
	}, Steps: []resource.TestStep{
		{Config: initial, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(func(s *terraform.State) error {
			id = s.RootModule().Resources[slaAddress].Primary.ID
			scheduleID = s.RootModule().Resources[scheduleAddress].Primary.ID
			return nil
		}, checkTimestamp(false), resource.TestCheckResourceAttr(slaAddress, "pause_conditions.0.priority", "7"), resource.TestCheckResourceAttr(slaAddress, "pause_conditions.0.resume_policy", "condition_no_longer_matches"), resource.TestCheckResourceAttr(slaAddress, "action_definitions.#", "3"), resource.TestCheckResourceAttr(slaAddress, "action_definitions.0.offset_seconds", "-60"), resource.TestCheckResourceAttr(slaAddress, "action_definitions.1.offset_seconds", "-60"))},
		{ResourceName: scheduleAddress, ImportState: true, ImportStateVerify: true},
		{ResourceName: slaAddress, ImportState: true, ImportStateVerify: true},
		{ResourceName: slaAddress, ImportState: true, ImportStateKind: resource.ImportBlockWithID},
		{Config: initial, PlanOnly: true},
		{Config: omittedCriteria, ConfigPlanChecks: noChangePlans, Check: resource.ComposeTestCheckFunc(checkTimestamp(false), unchangedChildren, resource.TestCheckResourceAttr(slaAddress, "attachment_criteria.#", "1"))},
		{Config: omittedCriteria, ConfigPlanChecks: noChangePlans, Check: checkTimestamp(false)},
		{Config: unmanagedCriteria, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(checkTimestamp(true), unchangedChildren, resource.TestCheckResourceAttr(slaAddress, "attachment_criteria.#", "1"))},
		{Config: targetUpdated, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(checkTimestamp(true), unchangedChildren, resource.TestCheckResourceAttr(slaAddress, "target_duration_seconds", "7200"))},
		{PreConfig: func() {
			response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2UpdateSlaDefinitionWithBody(context.Background(), id, "application/json", strings.NewReader(`{"attachmentCriteria":[{"type":"ticket_status","op":"equals","value":"Done"}]}`))
			recordServerUpdate(response, err)
		}, Config: targetUpdated, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(checkTimestamp(false), unchangedChildren, resource.TestCheckResourceAttr(slaAddress, "attachment_criteria.0.type", "ticket_status"))},
		{Config: actionsUpdated, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(checkTimestamp(true), newActionIDs, resource.TestCheckResourceAttr(slaAddress, "action_definitions.2.offset_seconds", "120"))},
		{ResourceName: slaAddress, ImportState: true, ImportStateVerify: true},
		{Config: actionsUpdated, PlanOnly: true},
		{Config: actionsReordered, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(checkTimestamp(true), resource.TestCheckResourceAttr(slaAddress, "action_definitions.#", "3"), resource.TestCheckResourceAttr(slaAddress, "action_definitions.0.offset_seconds", "120"))},
		{Config: actionsReordered, PlanOnly: true},
		{Config: updated, ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(func(s *terraform.State) error {
			if s.RootModule().Resources[slaAddress].Primary.ID != id {
				return fmt.Errorf("SLA identity changed")
			}
			return nil
		}, checkTimestamp(true), resource.TestCheckResourceAttr(slaAddress, "schedule_id", ""), resource.TestCheckNoResourceAttr(slaAddress, "policy_group"), resource.TestCheckResourceAttr(slaAddress, "pause_conditions.#", "0"), resource.TestCheckResourceAttr(slaAddress, "attachment_criteria.#", "0"), resource.TestCheckResourceAttr(slaAddress, "archived", "true"), resource.TestCheckResourceAttrSet(slaAddress, "archived_at"), resource.TestCheckResourceAttr(slaAddress, "action_definitions.#", "0"))},
		{PreConfig: func() {
			response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2UpdateSlaDefinitionWithBody(context.Background(), id, "application/json", strings.NewReader(`{"name":"External drift"}`))
			recordServerUpdate(response, err)
		}, Config: updated, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(slaAddress, plancheck.ResourceActionUpdate)}, PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}, Check: checkTimestamp(true)},
		{Config: strings.Replace(updated, "archived = true", "archived = false", 1), ConfigPlanChecks: emptyPlans(), Check: resource.ComposeTestCheckFunc(checkTimestamp(true), resource.TestCheckResourceAttr(slaAddress, "archived", "false"), resource.TestCheckNoResourceAttr(slaAddress, "archived_at"))},
	}})
}
