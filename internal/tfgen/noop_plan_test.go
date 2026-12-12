package tfgen

import (
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
)

func TestGeneratedNoopPlanOptIn(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		compiled := &catalog.Catalog{Resources: []catalog.CompiledResource{{Name: "example", PreserveNoopComputed: enabled, Identity: catalog.Identity{Attribute: "id"}, Attributes: []catalog.CompiledAttribute{{Name: "id", Mode: "computed", Type: schemaTestType("string")}}}}}
		items := entries(compiled)
		out, err := renderLifecycle(items[0])
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(out), "PreserveNoopComputed: true") != enabled && strings.Contains(string(out), "PreserveNoopComputed:true") != enabled {
			t.Fatal("generated lifecycle lost opt-in boundary")
		}
	}
}
