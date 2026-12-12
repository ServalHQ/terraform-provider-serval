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
	raw, err := os.ReadFile("../directgen/testdata/resources.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatal(err)
	}
	t.Run("all managed kinds", func(t *testing.T) { testGeneratedExportNoop(t, fixtures) })
	var profile map[string]any
	if err = json.Unmarshal(fixtures["access_profile"], &profile); err != nil {
		t.Fatal(err)
	}
	profile["data"].(map[string]any)["birthright"] = nil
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
	var sla map[string]any
	if err = json.Unmarshal(fixtures["sla_definition"], &sla); err != nil {
		t.Fatal(err)
	}
	sla["data"].(map[string]any)["scheduleId"] = ""
	sla["data"].(map[string]any)["useCalendarTime"] = true
	fixtures["sla_definition"], err = json.Marshal(sla)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("unlinked SLA", func(t *testing.T) { testGeneratedExportNoop(t, fixtures) })
}

func testGeneratedExportNoop(t *testing.T, fixtures map[string]json.RawMessage) {
	t.Helper()
	var err error
	objects := map[string]json.RawMessage{}
	resources := []providerexport.Resource{}
	for _, kind := range providerexport.SupportedResourceTypes() {
		name := strings.TrimPrefix(kind, "serval_")
		body := fixtures[name]
		var envelope struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err = json.Unmarshal(body, &envelope); err != nil {
			t.Fatal(err)
		}
		objects["/v2/"+dataSourcePaths[name]+"/"+envelope.Data.ID] = body
		resources = append(resources, providerexport.Resource{Type: kind, Name: "exported", RawJSON: body})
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
	for name, contents := range map[string][]byte{
		"main.tf":           []byte(providerConfig(server.URL, false) + result.HCL),
		"terraform.tfstate": result.StateJSON,
	} {
		if err = os.WriteFile(filepath.Join(directory, name), contents, 0600); err != nil {
			t.Fatal(err)
		}
	}
	resource.Test(t, resource.TestCase{
		IsUnitTest: true,
		Steps:      []resource.TestStep{{ConfigDirectory: config.StaticDirectory(directory), ProtoV6ProviderFactories: factories(), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{exportPlanIsEmpty{}}}}},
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
