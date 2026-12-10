package tfgen

import (
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
)

func TestExportCapabilityDoesNotDisableTerraformRegistration(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		enabled := !disabled
		compiled := &catalog.Catalog{Resources: []catalog.CompiledResource{{Name: "example", Export: &enabled}}, DataSources: []catalog.CompiledDataSource{{Name: "example"}}}
		items := entries(compiled)
		output, err := renderExportRegistry(items, "fixture")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(output), `"serval_example"`) == disabled {
			t.Fatalf("export capability ignored: %s", output)
		}
		if strings.Contains(string(output), `"fixture/resources/example"`) == disabled {
			t.Fatal("disabled export import retained or enabled import missing")
		}
		registry, err := renderRegistry(items, "fixture")
		if err != nil {
			t.Fatal(err)
		}
		for _, constructor := range []string{"resources_example.NewResource(client)", "datasources_example.NewDataSource(client)"} {
			if !strings.Contains(string(registry), constructor) {
				t.Fatalf("export toggle removed Terraform registration: %s", registry)
			}
		}
	}
}
