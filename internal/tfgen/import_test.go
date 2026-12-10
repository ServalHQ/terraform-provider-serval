package tfgen

import (
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
)

func TestExportExcludesRequestOnlyRequiredScope(t *testing.T) {
	item := entry{name: "scoped", identity: "id", imports: []string{"scope", "id"}, attributes: []catalog.CompiledAttribute{{Name: "id", Mode: "computed"}, {Name: "scope", Mode: "required"}}, operations: []catalog.CompiledOperation{{Role: "read", Response: &catalog.CompiledResponse{Fields: []catalog.CompiledField{{Attribute: "id"}}}}}}
	if exportable(item) {
		t.Fatal("request-only scope advertised as exportable")
	}
	output, err := renderExportRegistry([]entry{item}, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(output), `"serval_scoped"`) || strings.Contains(string(output), `"fixture/resources/scoped"`) {
		t.Fatalf("unsupported export binding emitted: %s", output)
	}
	item.operations[0].Response.Fields = append(item.operations[0].Response.Fields, catalog.CompiledField{Attribute: "scope"})
	if !exportable(item) {
		t.Fatal("fully reconstructible scope not exportable")
	}
}
