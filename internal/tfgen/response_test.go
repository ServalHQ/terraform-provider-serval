package tfgen

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
)

func TestResponseProjectionDefaultsRequireOptIn(t *testing.T) {
	value := &catalog.TerraformType{Kind: "object", Properties: []catalog.Property{
		{Name: "enabled", Type: schemaTestType("boolean")},
		{Name: "unmanaged", Type: schemaTestType("boolean")},
	}}
	fields := map[string]catalog.CompiledFieldOverride{
		"enabled":   {Mode: "optional_computed", Default: json.RawMessage(`false`), ResponseDefault: true},
		"unmanaged": {Mode: "optional_computed", Default: json.RawMessage(`true`)},
	}
	projection, err := renderResponseProjection(value, fields)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(projection, `"enabled":&apijson.ResponseProjection{Default:json.RawMessage("false")}`) || strings.Contains(projection, "unmanaged") {
		t.Fatalf("response defaults did not honor opt-in: %s", projection)
	}
}
