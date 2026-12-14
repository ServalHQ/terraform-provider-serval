package acceptance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	providerexport "github.com/ServalHQ/terraform-provider-serval/pkg/export"
	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

func TestTerraformGeneratedExportNoop(t *testing.T) {
	terraformExecutable(t)
	fixtures := generatedExportFixtures(t)
	t.Run("all managed kinds", func(t *testing.T) { testGeneratedExportNoop(t, fixtures) })
	var profile map[string]any
	if err := json.Unmarshal(fixtures["access_profile"], &profile); err != nil {
		t.Fatal(err)
	}
	profile["data"].(map[string]any)["birthright"] = nil
	var err error
	fixtures["access_profile"], err = json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("absent birthright", func(t *testing.T) { testGeneratedExportNoop(t, fixtures) })
	var group map[string]any
	if err = json.Unmarshal(fixtures["group"], &group); err != nil {
		t.Fatal(err)
	}
	group["data"].(map[string]any)["configurationTeamId"] = "00000000-0000-4000-8000-000000000010"
	fixtures["group"], err = json.Marshal(group)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("workspace-owned group", func(t *testing.T) { testGeneratedExportNoop(t, fixtures) })
}

func generatedExportFixtures(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile("../directgen/testdata/resources.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatal(err)
	}
	return fixtures
}

func TestTerraformOwnershipExportNoop(t *testing.T) {
	terraformExecutable(t)
	fixtures := generatedExportFixtures(t)
	const userID = "00000000-0000-4000-8000-000000000014"
	const groupID = "00000000-0000-4000-8000-000000000011"
	const roleID = "00000000-0000-4000-8000-000000000003"
	var relationship, role map[string]any
	if err := json.Unmarshal(fixtures["access_relationship"], &relationship); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(fixtures["app_resource_role"], &role); err != nil {
		t.Fatal(err)
	}
	owner := relationship["data"].(map[string]any)
	owner["subjectId"], owner["subjectType"] = roleID, "ACCESS_RELATIONSHIP_SUBJECT_TYPE_ENTITLEMENT"
	owner["targetId"], owner["targetType"] = groupID, "ACCESS_RELATIONSHIP_TARGET_TYPE_GROUP"
	role["owners"] = []any{owner}
	for kind, envelope := range map[string]map[string]any{"access_relationship": relationship, "app_resource_role": role} {
		encoded, err := json.Marshal(envelope)
		if err != nil {
			t.Fatal(err)
		}
		fixtures[kind] = encoded
	}
	var resources []providerexport.Resource
	for _, kind := range []string{providerexport.ResourceTypeAppInstance, providerexport.ResourceTypeAppResource, providerexport.ResourceTypeAppResourceRole, providerexport.ResourceTypeGroup, providerexport.ResourceTypeAccessRelationship} {
		resources = append(resources, providerexport.Resource{Type: kind, Name: "exported", RawJSON: fixtures[strings.TrimPrefix(kind, "serval_")]})
	}
	check := resource.ComposeTestCheckFunc(
		resource.TestCheckTypeSetElemAttr("serval_app_instance.exported", "owners.user_ids.*", userID),
		resource.TestCheckTypeSetElemNestedAttrs("serval_app_resource.exported", "owners.*", map[string]string{"target_id": userID}),
		resource.TestCheckTypeSetElemNestedAttrs("serval_app_resource_role.exported", "owners.*", map[string]string{"target_id": groupID, "id": owner["id"].(string)}),
		resource.TestCheckResourceAttr("serval_access_relationship.exported", "subject_id", roleID),
		resource.TestCheckResourceAttr("serval_access_relationship.exported", "target_id", groupID),
	)
	testGeneratedResourceExportNoop(t, resources, check,
		"serval_app_instance.exported", "serval_app_resource.exported", "serval_app_resource_role.exported", "serval_access_relationship.exported")
}

func testGeneratedExportNoop(t *testing.T, fixtures map[string]json.RawMessage) {
	t.Helper()
	resources := []providerexport.Resource{}
	for _, kind := range providerexport.SupportedResourceTypes() {
		name := strings.TrimPrefix(kind, "serval_")
		resources = append(resources, providerexport.Resource{Type: kind, Name: "exported", RawJSON: fixtures[name]})
	}
	testGeneratedResourceExportNoop(t, resources, nil)
}

func testGeneratedResourceExportNoop(t *testing.T, resources []providerexport.Resource, check resource.TestCheckFunc, imports ...string) {
	t.Helper()
	objects := map[string]json.RawMessage{}
	for _, exported := range resources {
		name := strings.TrimPrefix(exported.Type, "serval_")
		var envelope struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(exported.RawJSON, &envelope); err != nil {
			t.Fatal(err)
		}
		objects["/v2/"+dataSourcePaths[name]+"/"+envelope.Data.ID] = exported.RawJSON
	}
	var mu sync.Mutex
	var unexpected []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		body, exists := objects[r.URL.Path]
		if !exists {
			http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
			return
		}
		if r.Method == http.MethodDelete {
			delete(objects, r.URL.Path)
			w.Write([]byte(`{}`))
			return
		}
		if r.Method != http.MethodGet {
			unexpected = append(unexpected, r.Method+" "+r.URL.String())
			http.Error(w, `{"message":"unexpected mutation"}`, 500)
			return
		}
		if strings.Contains(r.URL.Path, "/workflows/") || strings.Contains(r.URL.Path, "/forms/") || strings.Contains(r.URL.Path, "/skills/") {
			if r.URL.Query().Get("includePublished") != "true" {
				unexpected = append(unexpected, "missing published query")
				http.Error(w, `{}`, 500)
				return
			}
		}
		w.Write(body)
	}))
	defer server.Close()
	options := providerexport.DefaultOptions()
	options.ProviderAddress = "registry.terraform.io/servalhq/serval"
	result, err := providerexport.Generate(resources, options)
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	exportedConfig := providerConfig(server.URL, false) + result.HCL
	for name, contents := range map[string][]byte{
		"main.tf":           []byte(exportedConfig),
		"terraform.tfstate": result.StateJSON,
	} {
		if err = os.WriteFile(filepath.Join(directory, name), contents, 0600); err != nil {
			t.Fatal(err)
		}
	}
	step := resource.TestStep{ConfigDirectory: config.StaticDirectory(directory), ProtoV6ProviderFactories: factories(), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{exportPlanIsEmpty{}}}, Check: check}
	steps := []resource.TestStep{step}
	for _, address := range imports {
		steps = append(steps, resource.TestStep{Config: exportedConfig, ResourceName: address, ImportState: true, ImportStateVerify: true, ProtoV6ProviderFactories: factories()})
	}
	if len(imports) > 0 {
		steps = append(steps, resource.TestStep{Config: exportedConfig, ProtoV6ProviderFactories: factories(), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{exportPlanIsEmpty{}}}, Check: check})
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true,
		Steps:      steps,
	})
	mu.Lock()
	defer mu.Unlock()
	if len(unexpected) > 0 {
		t.Fatalf("export caused unexpected calls: %v", unexpected)
	}
}

type exportPlanIsEmpty struct{}

func (exportPlanIsEmpty) CheckPlan(_ context.Context, request plancheck.CheckPlanRequest, response *plancheck.CheckPlanResponse) {
	for _, change := range request.Plan.ResourceChanges {
		if !change.Change.Actions.NoOp() {
			data, _ := json.MarshalIndent(change.Change, "", "  ")
			response.Error = fmt.Errorf("exported %s has a nonempty plan: %s", change.Address, data)
			return
		}
	}
}
