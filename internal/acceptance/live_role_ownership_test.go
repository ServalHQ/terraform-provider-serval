package acceptance_test

import (
	"context"
	"fmt"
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
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// This uses an authored, disposable role. It does not establish behavior during
// a real integration sync or modify a synced production role.
func TestAccLiveRoleOwnershipCoexistence(t *testing.T) {
	if os.Getenv("SERVAL_TEST_LIVE") != "1" || os.Getenv("TF_ACC") != "1" {
		t.Skip("requires SERVAL_TEST_LIVE=1 and TF_ACC=1")
	}
	terraformExecutable(t)
	base := requiredLiveEnv(t, "SERVAL_TEST_BASE_URL")
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || !strings.HasSuffix(u.Hostname(), ".devcloud.servaldev.com") {
		t.Fatal("explicit HTTPS dev-cloud URL required")
	}
	workspace, user := requiredLiveEnv(t, "SERVAL_TEST_WORKSPACE_ID"), requiredLiveEnv(t, "SERVAL_TEST_USER_ID")
	config := apiclient.Config{BaseURL: base, ClientID: requiredLiveEnv(t, "SERVAL_TEST_CLIENT_ID"), ClientSecret: requiredLiveEnv(t, "SERVAL_TEST_CLIENT_SECRET")}
	client, err := apiclient.New(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SERVAL_BASE_URL", base)
	t.Setenv("SERVAL_BEARER_TOKEN", "")
	t.Setenv("SERVAL_CLIENT_ID", config.ClientID)
	t.Setenv("SERVAL_CLIENT_SECRET", config.ClientSecret)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	name := fmt.Sprintf("Terraform role ownership %d", time.Now().UnixNano())
	cleanup := func(call func(context.Context) (*http.Response, error)) {
		t.Cleanup(func() {
			cleanupCtx, done := context.WithTimeout(context.Background(), time.Minute)
			defer done()
			response, e := call(cleanupCtx)
			if e != nil {
				t.Error(e)
				return
			}
			response.Body.Close()
			if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusNotFound {
				t.Errorf("role fixture cleanup HTTP %d", response.StatusCode)
			}
		})
	}
	response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateCustomServiceWithBody(ctx, "application/json", relationshipBody(t, map[string]any{"teamId": workspace, "name": name, "domain": "role-ownership.example.test"}))
	service := relationshipLiveData(t, response, err)["id"].(string)
	cleanup(func(ctx context.Context) (*http.Response, error) {
		return client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteCustomService(ctx, service)
	})
	response, err = client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateAppInstanceWithBody(ctx, "application/json", relationshipBody(t, map[string]any{"teamId": workspace, "name": name, "customServiceId": service}))
	app := relationshipLiveData(t, response, err)["id"].(string)
	cleanup(func(ctx context.Context) (*http.Response, error) {
		preserve := true
		return client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteAppInstance(ctx, app, &papi.SvrelayPublicv2PublicAPIServiceV2DeleteAppInstanceParams{PreserveCustomService: &preserve})
	})
	response, err = client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateAppResourceWithBody(ctx, "application/json", relationshipBody(t, map[string]any{"appInstanceId": app, "name": name, "resourceType": "project"}))
	parent := relationshipLiveData(t, response, err)["id"].(string)
	cleanup(func(ctx context.Context) (*http.Response, error) {
		return client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteAppResource(ctx, parent)
	})
	response, err = client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateAppResourceRoleWithBody(ctx, "application/json", relationshipBody(t, map[string]any{"resourceId": parent, "name": name, "provisioningMethod": map[string]any{"manual": map[string]any{"teamQueue": map[string]any{}}}}))
	role := relationshipLiveData(t, response, err)["id"].(string)
	cleanup(func(ctx context.Context) (*http.Response, error) {
		return client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteAppResourceRole(ctx, role)
	})
	groups := []string{}
	for _, suffix := range []string{" unrelated owner", " replacement owner"} {
		response, err = client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateGroupWithBody(ctx, "application/json", relationshipBody(t, map[string]any{"name": name + suffix}))
		id := relationshipLiveData(t, response, err)["id"].(string)
		groups = append(groups, id)
		cleanup(func(ctx context.Context) (*http.Response, error) {
			return client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteGroup(ctx, id)
		})
	}
	var unrelated map[string]any
	var unrelatedID string
	createUnrelated := func() {
		response, err = client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateAccessRelationshipWithBody(ctx, "application/json", relationshipBody(t, map[string]any{"subjectType": "ACCESS_RELATIONSHIP_SUBJECT_TYPE_ENTITLEMENT", "subjectId": role, "relationshipType": "ACCESS_RELATIONSHIP_TYPE_OWNER", "targetType": "ACCESS_RELATIONSHIP_TARGET_TYPE_GROUP", "targetId": groups[0]}))
		unrelated = relationshipLiveData(t, response, err)
		unrelatedID = unrelated["id"].(string)
	}
	cleanup(func(ctx context.Context) (*http.Response, error) {
		if unrelatedID == "" {
			return &http.Response{StatusCode: 404, Body: http.NoBody}, nil
		}
		return client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteAccessRelationship(ctx, unrelatedID)
	})
	var managed string
	cleanup(func(ctx context.Context) (*http.Response, error) {
		if managed == "" {
			return &http.Response{StatusCode: 404, Body: http.NoBody}, nil
		}
		return client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteAccessRelationship(ctx, managed)
	})
	const subjectAddress = "serval_app_resource_role.subject"
	configuration := func(roleName, targetType, target string, withOwner, importRole bool) string {
		result := fmt.Sprintf(`terraform {
  required_providers {
    serval = { source = "ServalHQ/serval" }
  }
}
provider "serval" {}
resource "serval_app_resource_role" "subject" {
  resource_id = %q
  name = %q
  provisioning_method = { manual = { team_queue = {} } }
}
`, parent, roleName)
		if importRole {
			result += fmt.Sprintf("import {\n  to = %s\n  id = %q\n}\n", subjectAddress, role)
		}
		if withOwner {
			result += fmt.Sprintf(`resource "serval_access_relationship" "test" {
  subject_type = "ACCESS_RELATIONSHIP_SUBJECT_TYPE_ENTITLEMENT"
  subject_id = serval_app_resource_role.subject.id
  relationship_type = "ACCESS_RELATIONSHIP_TYPE_OWNER"
  target_type = "ACCESS_RELATIONSHIP_TARGET_TYPE_%s"
  target_id = %q
}
data "serval_access_relationship" "test" { id = serval_access_relationship.test.id }
data "serval_access_relationships" "test" {
  subject_type = "ACCESS_RELATIONSHIP_SUBJECT_TYPE_ENTITLEMENT"
  subject_id = serval_app_resource_role.subject.id
  depends_on = [serval_access_relationship.test]
}
`, targetType, target)
		}
		return result
	}
	preserved := func(state *terraform.State) error {
		if unrelatedID != "" {
			response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetAccessRelationship(ctx, unrelatedID)
			if !reflect.DeepEqual(relationshipLiveData(t, response, err), unrelated) {
				return fmt.Errorf("parent/relationship update changed unrelated owner link")
			}
		}
		if state.RootModule().Resources[subjectAddress].Primary.ID != role {
			return fmt.Errorf("parent role identity changed")
		}
		return nil
	}
	capture := func(state *terraform.State) error {
		id := state.RootModule().Resources[relationshipAddress].Primary.ID
		if managed != "" && id != managed {
			return fmt.Errorf("relationship target update replaced identity")
		}
		managed = id
		return preserved(state)
	}
	resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: factories(), CheckDestroy: func(*terraform.State) error {
		includeDeleted := false
		response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetAppResourceRole(ctx, role, &papi.SvrelayPublicv2PublicAPIServiceV2GetAppResourceRoleParams{IncludeDeleted: &includeDeleted})
		if err != nil {
			return err
		}
		response.Body.Close()
		if response.StatusCode != 404 {
			return fmt.Errorf("managed parent role survived destroy HTTP %d", response.StatusCode)
		}
		return nil
	}, Steps: []resource.TestStep{
		{Config: configuration(name, "", "", false, true), Check: preserved, ConfigPlanChecks: emptyPlans()},
		{PreConfig: createUnrelated, Config: configuration(name, "USER", user, true, false), Check: resource.ComposeTestCheckFunc(capture, resource.TestCheckResourceAttr("data.serval_access_relationships.test", "items.#", "2")), ConfigPlanChecks: emptyPlans()},
		{ResourceName: relationshipAddress, ImportState: true, ImportStateVerify: true},
		{ResourceName: relationshipAddress, ImportState: true, ImportStateKind: resource.ImportBlockWithID},
		{Config: configuration(name+" edited", "USER", user, true, false), Check: capture, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(subjectAddress, plancheck.ResourceActionUpdate)}, PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
		{Config: configuration(name+" edited", "GROUP", groups[1], true, false), Check: resource.ComposeTestCheckFunc(capture, resource.TestCheckResourceAttr("data.serval_access_relationship.test", "target_id", groups[1])), ConfigPlanChecks: emptyPlans()},
		{Config: configuration(name+" edited", "", "", false, false), Check: func(state *terraform.State) error {
			if err := preserved(state); err != nil {
				return err
			}
			response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetAccessRelationship(ctx, managed)
			if err != nil {
				return err
			}
			response.Body.Close()
			if response.StatusCode != 404 {
				return fmt.Errorf("owner deletion failed HTTP %d", response.StatusCode)
			}
			return nil
		}, ConfigPlanChecks: emptyPlans()},
	}})
}

func TestTerraformRoleOmittedOwnersRemainUnmanaged(t *testing.T) {
	terraformExecutable(t)
	fixture := newRoleFixture(t)
	fixture.roles["imported-role"] = map[string]any{
		"id": "imported-role", "resourceId": "resource-1", "name": "Imported", "description": "",
		"scopedId": "role_abcdefghijklmnopqrstuv", "requestsEnabled": false, "requireFormConfirmation": false, "isIngested": false,
		"provisioningMethod": map[string]any{"manual": map[string]any{"teamQueue": map[string]any{}}},
	}
	owner := map[string]any{"targetId": "owner-1", "targetType": "ACCESS_RELATIONSHIP_TARGET_TYPE_USER"}
	fixture.setOwners("imported-role", []any{owner})
	initial := roleConfig(fixture.server.URL, "resource-1", "Imported", `manual = { team_queue = {} }`, "")
	updated := roleConfig(fixture.server.URL, "resource-1", "Renamed", `manual = { team_queue = {} }`, "")
	resource.Test(t, resource.TestCase{IsUnitTest: true, ProtoV6ProviderFactories: factories(), CheckDestroy: fixture.checkDestroyed, Steps: []resource.TestStep{
		{Config: initial + `import {
  to = serval_app_resource_role.test
  id = "imported-role"
}
`, ConfigPlanChecks: emptyPlans()},
		{Config: updated, Check: resource.TestCheckTypeSetElemNestedAttrs(roleAddress, "owners.*", map[string]string{"target_id": "owner-1"}), ConfigPlanChecks: emptyPlans()},
		{PreConfig: func() {
			fixture.mu.Lock()
			defer fixture.mu.Unlock()
			fixture.setOwners("imported-role", []any{owner, map[string]any{"targetId": "owner-2", "targetType": "ACCESS_RELATIONSHIP_TARGET_TYPE_GROUP"}})
		}, Config: updated, Check: resource.TestCheckResourceAttr(roleAddress, "owners.#", "2"), ConfigPlanChecks: emptyPlans()},
	}})
	fixture.mu.Lock()
	defer fixture.mu.Unlock()
	if fixture.creates != 0 || fixture.updates != 1 {
		t.Fatalf("omitted ownership caused mutations: creates=%d updates=%d", fixture.creates, fixture.updates)
	}
	for _, body := range fixture.updateBodies {
		if _, exists := body["owners"]; exists {
			t.Fatal("omitted owners sent in parent update")
		}
	}
}
