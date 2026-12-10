package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient"
	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// This test seeds isolated objects with typed PAPI calls, then exercises the real
// Terraform collection sources using machine credentials. It never adopts the
// seed objects into Terraform, and verifies that discovery leaves them unchanged.
func TestAccLiveCollectionDataSources(t *testing.T) {
	if os.Getenv("SERVAL_TEST_LIVE") != "1" || os.Getenv("TF_ACC") != "1" {
		t.Skip("live collection tests require SERVAL_TEST_LIVE=1 and TF_ACC=1")
	}
	terraformExecutable(t)
	baseURL := requiredLiveEnv(t, "SERVAL_TEST_BASE_URL")
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme != "https" || !strings.HasSuffix(parsed.Hostname(), ".devcloud.servaldev.com") {
		t.Fatal("SERVAL_TEST_BASE_URL must explicitly target an HTTPS dev-cloud deployment")
	}
	workspace := requiredLiveEnv(t, "SERVAL_TEST_WORKSPACE_ID")
	otherWorkspace := requiredLiveEnv(t, "SERVAL_TEST_OTHER_WORKSPACE_ID")
	if workspace == otherWorkspace {
		t.Fatal("collection scope checks require two distinct workspaces")
	}
	userID := requiredLiveEnv(t, "SERVAL_TEST_USER_ID")
	config := apiclient.Config{BaseURL: baseURL, ClientID: requiredLiveEnv(t, "SERVAL_TEST_CLIENT_ID"), ClientSecret: requiredLiveEnv(t, "SERVAL_TEST_CLIENT_SECRET")}
	client, err := apiclient.New(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SERVAL_BASE_URL", baseURL)
	t.Setenv("SERVAL_BEARER_TOKEN", "")
	t.Setenv("SERVAL_CLIENT_ID", config.ClientID)
	t.Setenv("SERVAL_CLIENT_SECRET", config.ClientSecret)
	prefix := fmt.Sprintf("Terraform collections %d", time.Now().UnixNano())
	type snapshot struct {
		before *liveLookupRead
		read   func(context.Context) (*http.Response, error)
	}
	var snapshots []snapshot
	create := func(label string, body map[string]any,
		write func(context.Context, string, io.Reader, ...papi.RequestEditorFn) (*http.Response, error),
		remove func(context.Context, string, ...papi.RequestEditorFn) (*http.Response, error),
		read func(context.Context, string) (*http.Response, error),
	) string {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		created, err := liveLookupObject(func(ctx context.Context) (*http.Response, error) {
			return write(ctx, "application/json", bytes.NewReader(raw))
		})
		if err != nil {
			t.Fatalf("create %s fixture: %v", label, err)
		}
		id, ok := created.Data["id"].(string)
		if !ok || id == "" {
			t.Fatalf("create %s fixture returned no ID", label)
		}
		readOne := func(ctx context.Context) (*http.Response, error) { return read(ctx, id) }
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			response, err := remove(ctx, id)
			if err != nil {
				t.Errorf("delete %s fixture: %v", label, err)
				return
			}
			response.Body.Close()
			if response.StatusCode != http.StatusNotFound && (response.StatusCode < 200 || response.StatusCode >= 300) {
				t.Errorf("delete %s fixture: HTTP %d", label, response.StatusCode)
				return
			}
			response, err = readOne(ctx)
			if err != nil {
				t.Errorf("verify deleted %s fixture: %v", label, err)
				return
			}
			response.Body.Close()
			if response.StatusCode != http.StatusNotFound {
				t.Errorf("deleted %s fixture remains readable: HTTP %d", label, response.StatusCode)
			}
		})
		before, err := liveLookupObject(readOne)
		if err != nil {
			t.Fatal(err)
		}
		snapshots = append(snapshots, snapshot{before: before, read: readOne})
		return id
	}
	readSkill := func(ctx context.Context, id string) (*http.Response, error) {
		return client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetSkill(ctx, id, nil)
	}
	var helpDeskID, catalystID string
	for _, kind := range []string{"SKILL_TYPE_HELP_DESK", "SKILL_TYPE_CATALYST"} {
		id := create(kind, map[string]any{"teamId": workspace, "name": prefix + " " + kind, "description": "Use for collection discovery acceptance.", "content": "Check the requested configuration before publishing.", "skillType": kind, "isPublished": true},
			client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateSkillWithBody, client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteSkill, readSkill)
		if kind == "SKILL_TYPE_HELP_DESK" {
			helpDeskID = id
		} else {
			catalystID = id
		}
	}
	formID := create("form", map[string]any{"teamId": workspace, "name": prefix + " form", "description": "Draft collection fixture.", "content": `import { view, field, Form } from "serval/forms"; export const main = view({ fn: () => { const [details, Details] = field.text("details", { label: "Details" }); return <Form><Details /></Form>; } });`, "isPublished": false},
		client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateFormWithBody, client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteForm,
		func(ctx context.Context, id string) (*http.Response, error) {
			return client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetForm(ctx, id, nil)
		})
	// ANY steps require a primary (notify=true) approver. Creating this unused
	// definition does not create an approval request or send a notification.
	approvalID := create("named approval", map[string]any{"teamId": workspace, "name": prefix + " approval", "steps": []any{map[string]any{"rule": "APPROVAL_PROCEDURE_STEP_RULE_ANY", "approvers": []any{map[string]any{"user": map[string]any{"userId": userID}, "notify": true}}}}},
		client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateApprovalProcedureWithBody, client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteApprovalProcedure,
		func(ctx context.Context, id string) (*http.Response, error) {
			return client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetApprovalProcedure(ctx, id)
		})
	profileID := create("access profile", map[string]any{"teamId": workspace, "name": prefix + " profile", "matchingCriteria": map[string]any{}},
		client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateAccessProfileWithBody, client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteAccessProfile,
		func(ctx context.Context, id string) (*http.Response, error) {
			return client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetAccessProfile(ctx, id)
		})
	grantID := create("profile grant", map[string]any{"accessProfileId": profileID, "skillId": helpDeskID},
		client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateAccessProfileGrantWithBody, client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteAccessProfileGrant,
		func(ctx context.Context, id string) (*http.Response, error) {
			return client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetAccessProfileGrant(ctx, id)
		})
	// Creating a grant changes the profile's deprecated read-only grant summary.
	// Snapshot again after setup so this assertion measures only discovery.
	for i := range snapshots {
		snapshots[i].before, err = liveLookupObject(snapshots[i].read)
		if err != nil {
			t.Fatal(err)
		}
	}
	configuration := fmt.Sprintf(`terraform {
 required_providers { serval = { source = "ServalHQ/serval" } }
}
provider "serval" {}
data "serval_skills" "help_desk" { workspace_id = %[1]q }
data "serval_skills" "unspecified" {
 workspace_id = %[1]q
 skill_type = "SKILL_TYPE_UNSPECIFIED"
}
data "serval_skills" "catalyst" {
 workspace_id = %[1]q
 skill_type = "SKILL_TYPE_CATALYST"
}
data "serval_forms" "drafts" {
 workspace_id = %[1]q
 is_published = false
}
data "serval_approval_procedures" "named" { workspace_id = %[1]q }
data "serval_access_profiles" "profiles" { workspace_id = %[1]q }
data "serval_access_profile_grants" "skill" {
 workspace_id = %[1]q
 access_profile_id = %[3]q
 skill_id = %[4]q
}
data "serval_access_profile_grants" "empty" {
 workspace_id = %[1]q
 form_id = %[5]q
}
data "serval_skills" "other" { workspace_id = %[2]q }
`, workspace, otherWorkspace, profileID, helpDeskID, formID)
	contains := func(address, id string, want bool) resource.TestCheckFunc {
		return func(state *terraform.State) error {
			entry := state.RootModule().Resources[address]
			if entry == nil || entry.Primary == nil {
				return fmt.Errorf("missing collection %s", address)
			}
			found := false
			for key, value := range entry.Primary.Attributes {
				if strings.HasPrefix(key, "items.") && strings.HasSuffix(key, ".id") && value == id {
					found = true
				}
			}
			if found != want {
				return fmt.Errorf("%s contains expected object: got %t, want %t", address, found, want)
			}
			return nil
		}
	}
	unchanged := func(*terraform.State) error {
		for _, snapshot := range snapshots {
			current, err := liveLookupObject(snapshot.read)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(snapshot.before, current) {
				return fmt.Errorf("collection discovery changed a seed object")
			}
		}
		return nil
	}
	checks := resource.ComposeTestCheckFunc(
		contains("data.serval_skills.help_desk", helpDeskID, true), contains("data.serval_skills.help_desk", catalystID, false),
		contains("data.serval_skills.unspecified", helpDeskID, true), contains("data.serval_skills.unspecified", catalystID, false),
		contains("data.serval_skills.catalyst", catalystID, true), contains("data.serval_skills.catalyst", helpDeskID, false),
		contains("data.serval_skills.other", helpDeskID, false), contains("data.serval_forms.drafts", formID, true),
		contains("data.serval_approval_procedures.named", approvalID, true), contains("data.serval_access_profiles.profiles", profileID, true),
		contains("data.serval_access_profile_grants.skill", grantID, true),
		resource.TestCheckResourceAttr("data.serval_access_profile_grants.skill", "items.#", "1"),
		resource.TestCheckResourceAttr("data.serval_access_profile_grants.empty", "items.#", "0"), unchanged,
	)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(), CheckDestroy: unchanged,
		Steps: []resource.TestStep{
			{Config: configuration, Check: checks, ConfigPlanChecks: emptyPlans()},
			{Config: configuration, PlanOnly: true, ConfigPlanChecks: emptyPlans()},
			{Config: configuration, Check: checks, ConfigPlanChecks: emptyPlans()},
		},
	})
}
