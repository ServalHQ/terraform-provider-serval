package acceptance_test

import (
	"context"
	"encoding/json"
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

// This test uses pre-existing, explicitly supplied dev-cloud fixtures. It validates
// real PAPI/DB behavior; it does not create an upstream Okta group or simulate sync.
func TestAccLiveExternalIDLookupLinkedRole(t *testing.T) {
	if os.Getenv("SERVAL_TEST_LIVE") != "1" || os.Getenv("TF_ACC") != "1" {
		t.Skip("live lookup tests require SERVAL_TEST_LIVE=1 and TF_ACC=1")
	}
	terraformExecutable(t)
	baseURL := requiredLiveEnv(t, "SERVAL_TEST_BASE_URL")
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme != "https" || !strings.HasSuffix(parsed.Hostname(), ".devcloud.servaldev.com") {
		t.Fatal("SERVAL_TEST_BASE_URL must explicitly target an HTTPS dev-cloud deployment")
	}
	appID := requiredLiveEnv(t, "SERVAL_TEST_LOOKUP_APP_INSTANCE_ID")
	externalID := requiredLiveEnv(t, "SERVAL_TEST_LOOKUP_EXTERNAL_ID")
	resourceType := requiredLiveEnv(t, "SERVAL_TEST_LOOKUP_RESOURCE_TYPE")
	sourceID := requiredLiveEnv(t, "SERVAL_TEST_LOOKUP_RESOURCE_ID")
	memberID := requiredLiveEnv(t, "SERVAL_TEST_LOOKUP_ROLE_ID")
	destinationID := requiredLiveEnv(t, "SERVAL_TEST_LOOKUP_DESTINATION_RESOURCE_ID")
	policyID := requiredLiveEnv(t, "SERVAL_TEST_LOOKUP_ACCESS_POLICY_ID")
	if sourceID == destinationID {
		t.Fatal("live lookup test requires a separate destination resource")
	}
	memberName := os.Getenv("SERVAL_TEST_LOOKUP_ROLE_NAME")
	if memberName == "" {
		memberName = "Member"
	}
	clientConfig := apiclient.Config{BaseURL: baseURL, BearerToken: os.Getenv("SERVAL_TEST_BEARER_TOKEN"), ClientID: os.Getenv("SERVAL_TEST_CLIENT_ID"), ClientSecret: os.Getenv("SERVAL_TEST_CLIENT_SECRET")}
	client, err := apiclient.New(clientConfig)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SERVAL_BASE_URL", baseURL)
	t.Setenv("SERVAL_BEARER_TOKEN", clientConfig.BearerToken)
	t.Setenv("SERVAL_CLIENT_ID", clientConfig.ClientID)
	t.Setenv("SERVAL_CLIENT_SECRET", clientConfig.ClientSecret)
	includeDeleted := false
	readResource := func(ctx context.Context) (*http.Response, error) {
		return client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetAppResource(ctx, sourceID)
	}
	readMember := func(ctx context.Context) (*http.Response, error) {
		return client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetAppResourceRole(ctx, memberID, &papi.SvrelayPublicv2PublicAPIServiceV2GetAppResourceRoleParams{IncludeDeleted: &includeDeleted})
	}
	sourceBefore, err := liveLookupObject(readResource)
	if err != nil {
		t.Fatal(err)
	}
	memberBefore, err := liveLookupObject(readMember)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]any{"id": sourceID, "appInstanceId": appID, "externalId": externalID, "resourceType": resourceType, "isIngested": true} {
		if sourceBefore.Data[key] != want {
			t.Fatalf("source fixture %s does not match the supplied lookup or ingestion ownership", key)
		}
	}
	for key, want := range map[string]any{"id": memberID, "resourceId": sourceID, "name": memberName, "isIngested": true} {
		if memberBefore.Data[key] != want {
			t.Fatalf("role fixture %s does not match the supplied lookup or ingestion ownership", key)
		}
	}
	checkSources := func(*terraform.State) error {
		currentSource, err := liveLookupObject(readResource)
		if err != nil {
			return err
		}
		currentMember, err := liveLookupObject(readMember)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(sourceBefore, currentSource) || !reflect.DeepEqual(memberBefore, currentMember) {
			return fmt.Errorf("read-only source resource or role changed during managed-role lifecycle")
		}
		return nil
	}
	name := fmt.Sprintf("Terraform lookup acceptance %d", time.Now().UnixNano())
	configuration := fmt.Sprintf(`terraform {
 required_providers {
  serval = { source = "ServalHQ/serval" }
 }
}
provider "serval" {}
data "serval_app_resource" "group" {
 app_instance_id = %q
 external_id = %q
 resource_type = %q
}
data "serval_app_resource_role" "member" {
 resource_id = data.serval_app_resource.group.id
 name = %q
}
data "serval_app_resource" "group_by_id" { id = %q }
data "serval_app_resource_role" "member_by_id" { id = %q }
resource "serval_app_resource_role" "test" {
 resource_id = %q
 name = %q
 access_policy_id = %q
 requests_enabled = true
 provisioning_method = {
  linked_roles = { linked_role_ids = [data.serval_app_resource_role.member.id] }
 }
}
`, appID, externalID, resourceType, memberName, sourceID, memberID, destinationID, name, policyID)
	var managedID string
	checks := resource.ComposeTestCheckFunc(
		captureRoleID(&managedID), checkSources,
		checkDataSourceParity(lookupResourceAddress, "data.serval_app_resource.group_by_id"),
		checkDataSourceParity(lookupMemberAddress, "data.serval_app_resource_role.member_by_id"),
		resource.TestCheckResourceAttr(lookupResourceAddress, "id", sourceID),
		resource.TestCheckResourceAttr(lookupMemberAddress, "id", memberID),
		resource.TestCheckResourceAttr(roleAddress, "resource_id", destinationID),
		resource.TestCheckResourceAttr(roleAddress, "provisioning_method.linked_roles.linked_role_ids.#", "1"),
		resource.TestCheckTypeSetElemAttr(roleAddress, "provisioning_method.linked_roles.linked_role_ids.*", memberID),
	)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories(),
		CheckDestroy: func(state *terraform.State) error {
			if managedID != "" {
				ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
				defer cancel()
				response, err := client.PAPI.SvrelayPublicv2PublicAPIServiceV2GetAppResourceRole(ctx, managedID, &papi.SvrelayPublicv2PublicAPIServiceV2GetAppResourceRoleParams{IncludeDeleted: &includeDeleted})
				if err != nil {
					return err
				}
				response.Body.Close()
				if response.StatusCode != http.StatusNotFound {
					return fmt.Errorf("owned test role still exists (HTTP %d)", response.StatusCode)
				}
			}
			return checkSources(state)
		},
		Steps: []resource.TestStep{
			{Config: configuration, Check: checks, ConfigPlanChecks: emptyPlans()},
			{Config: configuration, PlanOnly: true},
			{Config: configuration, Check: resource.ComposeTestCheckFunc(checkRoleID(&managedID), checkSources), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}, PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
		},
	})
}

type liveLookupRead struct {
	Data   map[string]any `json:"data"`
	Owners any            `json:"owners"`
}

func liveLookupObject(read func(context.Context) (*http.Response, error)) (*liveLookupRead, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	response, err := read(ctx)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if err := apiclient.CheckResponse(response); err != nil {
		return nil, err
	}
	var envelope liveLookupRead
	decoder := json.NewDecoder(response.Body)
	decoder.UseNumber()
	if err := decoder.Decode(&envelope); err != nil {
		return nil, fmt.Errorf("decode live object: %w", err)
	}
	if envelope.Data == nil {
		return nil, fmt.Errorf("live object response has no data")
	}
	return &envelope, nil
}
