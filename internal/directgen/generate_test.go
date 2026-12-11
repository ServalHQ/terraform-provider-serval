package directgen

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

func exportFixtures(t *testing.T) map[string]json.RawMessage {
	t.Helper()
	data, err := os.ReadFile("testdata/resources.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures map[string]json.RawMessage
	if err = json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	return fixtures
}

func TestGeneratedExportCoverage(t *testing.T) {
	fixtures := exportFixtures(t)
	if len(SupportedResourceTypes()) != 13 {
		t.Fatalf("export coverage: %v", SupportedResourceTypes())
	}
	for _, kind := range SupportedResourceTypes() {
		t.Run(kind, func(t *testing.T) {
			raw := fixtures[strings.TrimPrefix(kind, "serval_")]
			result, err := Generate([]Resource{{Type: kind, Name: "test", RawJSON: raw}}, DefaultOptions())
			if err != nil {
				t.Fatal(err)
			}
			file, diags := hclsyntax.ParseConfig([]byte(result.HCL), "export.tf", hcl.InitialPos)
			if diags.HasErrors() {
				t.Fatal(diags.Error())
			}
			body := file.Body.(*hclsyntax.Body).Blocks[0].Body
			if _, exists := body.Attributes["id"]; exists {
				t.Fatal("computed identity exported into configuration")
			}
			if len(body.Attributes) == 0 {
				t.Fatal("empty configuration")
			}
			var state stateFile
			if err = json.Unmarshal(result.StateJSON, &state); err != nil {
				t.Fatal(err)
			}
			binding, _ := GetRegistryEntry(kind)
			if state.Resources[0].Instances[0].SchemaVersion != uint64(binding.SchemaVersion) {
				t.Fatal("wrong schema version")
			}
			var attrs map[string]json.RawMessage
			if err = json.Unmarshal(state.Resources[0].Instances[0].Attributes, &attrs); err != nil {
				t.Fatal(err)
			}
			if string(attrs["id"]) == "null" {
				t.Fatal("missing identity")
			}
			if _, exists := attrs["workspace_id"]; exists {
				if _, legacy := attrs["team_id"]; legacy {
					t.Fatal("legacy team field leaked")
				}
			}
			if strings.Contains(result.HCL, "Unpublished UI") || strings.Contains(result.HCL, "draft workflow content") {
				t.Fatal("exported draft content")
			}
		})
	}
}

func TestExportDefersIndependentOwnersWithoutPartialOutput(t *testing.T) {
	const relationshipType = "serval_access_relationship"
	if _, supported := GetRegistryEntry(relationshipType); supported {
		t.Fatal("independent owner exported despite catalog deferral")
	}
	if _, supported := DescribeResourceType(relationshipType); supported {
		t.Fatal("deferred export type advertised to discovery")
	}
	fixtures := exportFixtures(t)
	parent := Resource{Type: ResourceTypeAppInstance, Name: "app", RawJSON: fixtures["app_instance"]}
	owner := Resource{Type: relationshipType, Name: "owner", RawJSON: fixtures["access_relationship"]}
	// These fixtures name the same app and owner, so exposing both would let the
	// full owner set recreate a deleted independent relationship.
	for _, batch := range [][]Resource{{owner}, {parent, owner}, {owner, parent}} {
		result, err := Generate(batch, DefaultOptions())
		if result != nil || err == nil || !strings.Contains(err.Error(), "unsupported resource type") || !strings.Contains(err.Error(), relationshipType) {
			t.Fatalf("competing export returned output: %+v, %v", result, err)
		}
	}
	result, err := Generate([]Resource{parent}, DefaultOptions())
	if err != nil || !strings.Contains(result.HCL, "owners") {
		t.Fatalf("existing parent owner export changed: %v", err)
	}
}

func TestExportRejectsIncompleteAndUnsupportedReads(t *testing.T) {
	for _, tc := range []Resource{
		{Type: ResourceTypeCustomService, Name: "invalid name", RawJSON: exportFixtures(t)["custom_service"]},
		{Type: "serval_user", Name: "user", RawJSON: json.RawMessage(`{"data":{"id":"u"}}`)},
		{Type: ResourceTypeCustomService, Name: "missing", RawJSON: json.RawMessage(`{"data":{"id":"s","name":"s"}}`)},
		{Type: ResourceTypeCustomService, Name: "missing_id", RawJSON: json.RawMessage(`{"data":{"name":"s","domain":"s.test","teamId":"w"}}`)},
		{Type: ResourceTypeWorkflow, Name: "draft", RawJSON: json.RawMessage(`{"data":{"id":"w","teamId":"t"},"publishedConfiguration":{}}`)},
	} {
		if _, err := Generate([]Resource{tc}, DefaultOptions()); err == nil {
			t.Fatalf("accepted incomplete %s", tc.Name)
		}
	}
}

func TestExportPreservesFalseEmptyAndEscaping(t *testing.T) {
	fixtures := exportFixtures(t)
	result, err := Generate([]Resource{
		{Type: ResourceTypeCustomService, Name: "service", RawJSON: fixtures["custom_service"]},
		{Type: ResourceTypeAppResourceRole, Name: "role", RawJSON: fixtures["app_resource_role"]},
	}, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`$${service}`, `%%{if enabled}`, `requests_enabled`, `false`, `linked_serval_groups`, `ids`, `[]`} {
		if !strings.Contains(result.HCL, want) {
			t.Fatalf("missing %q:\n%s", want, result.HCL)
		}
	}
	if strings.Contains(result.HCL, "is_ingested") || strings.Contains(result.HCL, "external_data") {
		t.Fatal("computed fields were exported")
	}
}

func TestExportDeterministicAndOptions(t *testing.T) {
	fixtures := exportFixtures(t)
	a := Resource{Type: ResourceTypeCustomService, Name: "a", RawJSON: fixtures["custom_service"]}
	b := Resource{Type: ResourceTypeWorkspace, Name: "b", RawJSON: fixtures["workspace"]}
	options := GenerateOptions{ProviderAddress: "registry.terraform.io/servalhq/serval", TerraformVersion: "1.13.5", Lineage: "export-test"}
	one, err := Generate([]Resource{a, b}, options)
	if err != nil {
		t.Fatal(err)
	}
	two, err := Generate([]Resource{b, a}, options)
	if err != nil {
		t.Fatal(err)
	}
	if string(one.StateJSON) != string(two.StateJSON) || one.HCL != two.HCL {
		t.Fatal("nondeterministic export")
	}
	var state stateFile
	if err = json.Unmarshal(one.StateJSON, &state); err != nil {
		t.Fatal(err)
	}
	if state.Lineage != "export-test" || state.TerraformVersion != "1.13.5" || !strings.Contains(state.Resources[0].Provider, options.ProviderAddress) {
		t.Fatal("export options lost")
	}
}
