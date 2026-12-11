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

func TestAccLiveAccessRelationships(t *testing.T) {
	if os.Getenv("SERVAL_TEST_LIVE") != "1" || os.Getenv("TF_ACC") != "1" {
		t.Skip("live tests require SERVAL_TEST_LIVE=1 and TF_ACC=1")
	}
	terraformExecutable(t)
	base := requiredLiveEnv(t, "SERVAL_TEST_BASE_URL")
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme != "https" || !strings.HasSuffix(parsed.Hostname(), ".devcloud.servaldev.com") {
		t.Fatal("SERVAL_TEST_BASE_URL must explicitly target an HTTPS dev-cloud deployment")
	}
	workspace := requiredLiveEnv(t, "SERVAL_TEST_WORKSPACE_ID")
	other := requiredLiveEnv(t, "SERVAL_TEST_OTHER_WORKSPACE_ID")
	if workspace == other {
		t.Fatal("replacement requires distinct test workspaces")
	}
	userID := requiredLiveEnv(t, "SERVAL_TEST_USER_ID")
	config := apiclient.Config{BaseURL: base, ClientID: requiredLiveEnv(t, "SERVAL_TEST_CLIENT_ID"), ClientSecret: requiredLiveEnv(t, "SERVAL_TEST_CLIENT_SECRET")}
	client, err := apiclient.New(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SERVAL_BASE_URL", base)
	t.Setenv("SERVAL_BEARER_TOKEN", "")
	t.Setenv("SERVAL_CLIENT_ID", config.ClientID)
	t.Setenv("SERVAL_CLIENT_SECRET", config.ClientSecret)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	name := fmt.Sprintf("Terraform ownership %d", time.Now().UnixNano())
	groups := []string{}
	for _, suffix := range []string{" target", " unrelated"} {
		response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateGroupWithBody(ctx, "application/json", relationshipBody(t, map[string]any{"name": name + suffix}))
		row := relationshipLiveData(t, response, err)
		id := row["id"].(string)
		groups = append(groups, id)
		t.Cleanup(func() {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), time.Minute)
			defer cleanupCancel()
			response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteGroup(cleanupCtx, id)
			checkLiveMutation(t, response, err)
		})
	}
	unmanagedBody := map[string]string{"subjectType": "ACCESS_RELATIONSHIP_SUBJECT_TYPE_TEAM", "subjectId": workspace, "relationshipType": "ACCESS_RELATIONSHIP_TYPE_OWNER", "targetType": "ACCESS_RELATIONSHIP_TARGET_TYPE_GROUP", "targetId": groups[1]}
	response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2CreateAccessRelationshipWithBody(ctx, "application/json", relationshipBody(t, unmanagedBody))
	unmanaged := relationshipLiveData(t, response, err)
	unmanagedID := unmanaged["id"].(string)
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), time.Minute)
		defer cleanupCancel()
		response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteAccessRelationship(cleanupCtx, unmanagedID)
		checkLiveMutation(t, response, err)
	})
	liveConfig := func(subject, targetType, target string) string {
		fixtureConfig := relationshipConfig(base, "TEAM", subject, targetType, target)
		return strings.Replace(fixtureConfig, providerConfig(base, false), `terraform {
  required_providers { serval = { source = "ServalHQ/serval" } }
}
provider "serval" {}
`, 1)
	}
	initial := liveConfig(workspace, "USER", userID)
	updated := liveConfig(workspace, "GROUP", groups[0])
	replaced := liveConfig(other, "GROUP", groups[0])
	var firstID, currentID string
	ids := map[string]bool{}
	capture := func(state *terraform.State) error {
		currentID = state.RootModule().Resources[relationshipAddress].Primary.ID
		ids[currentID] = true
		return nil
	}
	preserved := func(*terraform.State) error {
		response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetAccessRelationship(ctx, unmanagedID)
		row := relationshipLiveData(t, response, err)
		if row["targetId"] != groups[1] || row["subjectId"] != workspace {
			return fmt.Errorf("unrelated owner changed")
		}
		return nil
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(state *terraform.State) error {
			for id := range ids {
				response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetAccessRelationship(ctx, id)
				if err != nil {
					return err
				}
				response.Body.Close()
				if response.StatusCode != http.StatusNotFound {
					return fmt.Errorf("relationship %s still exists (HTTP %d)", id, response.StatusCode)
				}
			}
			return preserved(state)
		},
		Steps: []resource.TestStep{
			{Config: initial, Check: resource.ComposeTestCheckFunc(capture, preserved,
				func(*terraform.State) error { firstID = currentID; return nil },
				resource.TestCheckResourceAttr("data.serval_access_relationship.test", "target_id", userID),
				resource.TestCheckResourceAttr("data.serval_access_relationships.test", "items.#", "1")), ConfigPlanChecks: emptyPlans()},
			{ResourceName: relationshipAddress, ImportState: true, ImportStateVerify: true},
			{ResourceName: relationshipAddress, ImportState: true, ImportStateKind: resource.ImportBlockWithID},
			{Config: initial, PlanOnly: true, ConfigPlanChecks: emptyPlans()},
			{Config: updated, Check: resource.ComposeTestCheckFunc(preserved, func(state *terraform.State) error {
				if state.RootModule().Resources[relationshipAddress].Primary.ID != firstID {
					return fmt.Errorf("target update replaced relationship")
				}
				return nil
			}), ConfigPlanChecks: emptyPlans()},
			{PreConfig: func() {
				response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2UpdateAccessRelationshipWithBody(ctx, currentID, "application/json", relationshipBody(t, map[string]string{"relationshipType": "ACCESS_RELATIONSHIP_TYPE_OWNER", "targetType": "ACCESS_RELATIONSHIP_TARGET_TYPE_USER", "targetId": userID}))
				checkLiveMutation(t, response, err)
			}, Config: updated, Check: preserved, ConfigPlanChecks: relationshipAction(plancheck.ResourceActionUpdate)},
			{Config: replaced, Check: resource.ComposeTestCheckFunc(capture, preserved), ConfigPlanChecks: relationshipAction(plancheck.ResourceActionReplace)},
			{PreConfig: func() {
				response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2DeleteAccessRelationship(ctx, currentID)
				checkLiveMutation(t, response, err)
			}, Config: replaced, Check: resource.ComposeTestCheckFunc(capture, preserved), ConfigPlanChecks: relationshipAction(plancheck.ResourceActionCreate)},
		},
	})
}

func relationshipBody(t *testing.T, value any) *bytes.Reader {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(data)
}

func relationshipLiveData(t *testing.T, response *http.Response, err error) map[string]any {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("live relationship fixture request failed (HTTP %d)", response.StatusCode)
	}
	var decoded struct {
		Data map[string]any `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Data == nil {
		t.Fatal("live relationship fixture returned no object")
	}
	return decoded.Data
}
