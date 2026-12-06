package acceptance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestAccLiveLifecycle(t *testing.T) {
	if os.Getenv("SERVAL_TEST_LIVE") != "1" || os.Getenv("TF_ACC") != "1" {
		t.Skip("live lifecycle tests require SERVAL_TEST_LIVE=1 and TF_ACC=1")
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
		t.Fatal("replacement test requires two distinct test workspaces")
	}
	userID := requiredLiveEnv(t, "SERVAL_TEST_USER_ID")
	config := apiclient.Config{
		BaseURL:      baseURL,
		BearerToken:  os.Getenv("SERVAL_TEST_BEARER_TOKEN"),
		ClientID:     os.Getenv("SERVAL_TEST_CLIENT_ID"),
		ClientSecret: os.Getenv("SERVAL_TEST_CLIENT_SECRET"),
	}
	client, err := apiclient.New(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SERVAL_BASE_URL", baseURL)
	t.Setenv("SERVAL_BEARER_TOKEN", config.BearerToken)
	t.Setenv("SERVAL_CLIENT_ID", config.ClientID)
	t.Setenv("SERVAL_CLIENT_SECRET", config.ClientSecret)
	name := fmt.Sprintf("Terraform acceptance %d", time.Now().UnixNano())
	initial := liveConfig(workspace, name, "initial.example.test", userID)
	updated := liveConfig(workspace, name+" updated", "updated.example.test", userID)
	replaced := liveConfig(otherWorkspace, name+" updated", "updated.example.test", userID)
	var firstID, currentID string
	ids := map[string]bool{}
	capture := func(state *terraform.State) error {
		if err := captureID(&currentID)(state); err != nil {
			return err
		}
		ids[currentID] = true
		return nil
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(*terraform.State) error {
			for id := range ids {
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetCustomService(ctx, id)
				cancel()
				if err != nil {
					return err
				}
				response.Body.Close()
				if response.StatusCode != http.StatusNotFound {
					return fmt.Errorf("owned test custom service %s still exists (HTTP %d)", id, response.StatusCode)
				}
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: initial, Check: resource.ComposeTestCheckFunc(
				capture, captureID(&firstID),
				resource.TestCheckResourceAttrSet(serviceAddress, "scoped_id"),
				resource.TestCheckResourceAttrSet("data.serval_user.test", "email"),
			), ConfigPlanChecks: emptyPlans()},
			{ResourceName: serviceAddress, ImportState: true, ImportStateVerify: true},
			{ResourceName: serviceAddress, ImportState: true, ImportStateKind: resource.ImportBlockWithID},
			{Config: initial, PlanOnly: true},
			{Config: updated, Check: func(state *terraform.State) error { return sameID(state, firstID) }, ConfigPlanChecks: emptyPlans()},
			{PreConfig: func() {
				body, err := json.Marshal(map[string]string{"name": name + " external edit"})
				if err != nil {
					t.Fatal(err)
				}
				response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2UpdateCustomServiceWithBody(context.Background(), currentID, "application/json", bytes.NewReader(body))
				checkLiveMutation(t, response, err)
			}, Config: updated, ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serviceAddress, plancheck.ResourceActionUpdate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			}},
			{Config: replaced, Check: capture, ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serviceAddress, plancheck.ResourceActionReplace)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			}},
			{PreConfig: func() {
				response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteCustomService(context.Background(), currentID)
				checkLiveMutation(t, response, err)
			}, Config: replaced, Check: capture, ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(serviceAddress, plancheck.ResourceActionCreate)},
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			}},
		},
	})
}

func requiredLiveEnv(t *testing.T, name string) string {
	t.Helper()
	value := os.Getenv(name)
	if value == "" {
		t.Fatalf("%s is required for live acceptance", name)
	}
	return value
}

func liveConfig(workspace, name, domain, userID string) string {
	return fmt.Sprintf(`terraform {
  required_providers {
    serval = { source = "ServalHQ/serval" }
  }
}
provider "serval" {}
resource "serval_custom_service" "test" {
  workspace_id = %q
  name = %q
  domain = %q
}
data "serval_user" "test" { id = %q }
`, workspace, name, domain, userID)
}

func checkLiveMutation(t *testing.T, response *http.Response, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if err := apiclient.CheckResponse(response); err != nil {
		t.Fatal(err)
	}
}
