package catalog

import (
	"context"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/services/custom_service"
	"github.com/ServalHQ/terraform-provider-serval/internal/test_helpers"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestCustomServiceCatalogPreservesExistingFieldsAndCorrectsDomainRequirement(t *testing.T) {
	ctx := context.Background()
	compiled, err := CompileFile(ctx, "../../terraform.yaml", Options{})
	if err != nil {
		t.Fatal(err)
	}
	existing := custom_service.ResourceSchema(ctx)
	errors := test_helpers.ValidateResourceModelSchemaIntegrity((*custom_service.CustomServiceModel)(nil), existing)
	errors.Report(t)
	for _, resource := range compiled.Resources {
		if resource.Name != "custom_service" {
			continue
		}
		aliases := map[string]string{"id": "id", "workspace_id": "team_id", "name": "name", "domain": "domain"}
		seen := make(map[string]bool)
		for _, attribute := range resource.Attributes {
			legacyName, exists := aliases[attribute.Name]
			if !exists {
				continue
			}
			seen[attribute.Name] = true
			legacy := existing.Attributes[legacyName]
			if !legacy.GetType().Equal(types.StringType) || attribute.Type.Kind != "string" {
				t.Fatalf("type mismatch for %s", attribute.Name)
			}
			if attribute.Name == "domain" {
				if attribute.Mode != "required" {
					t.Fatal("domain must match the API's nonempty create requirement")
				}
			} else if (attribute.Mode == "required") != legacy.IsRequired() || (attribute.Mode == "computed") != legacy.IsComputed() || (attribute.Mode == "optional") != legacy.IsOptional() {
				t.Fatalf("mode mismatch for %s", attribute.Name)
			}
			if attribute.Name == "workspace_id" && !attribute.RequiresReplace {
				t.Fatal("workspace changes must still replace the resource")
			}
		}
		for name := range aliases {
			if !seen[name] {
				t.Errorf("missing existing field %s", name)
			}
		}
		return
	}
	t.Fatal("custom_service catalog example is missing")
}
