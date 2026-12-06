package directgen

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/zclconf/go-cty/cty"
)

func TestSensitiveStatePaths(t *testing.T) {
	child := map[string]schema.Attribute{"secret": schema.StringAttribute{Computed: true, Sensitive: true}}
	attrs := map[string]schema.Attribute{
		"token":   schema.StringAttribute{Computed: true, Sensitive: true},
		"entries": schema.SetNestedAttribute{Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: child}},
	}
	entry := cty.ObjectVal(map[string]cty.Value{"secret": cty.StringVal("value")})
	value := cty.ObjectVal(map[string]cty.Value{"token": cty.NullVal(cty.String), "entries": cty.SetVal([]cty.Value{entry})})
	paths, err := sensitivePaths(value, attrs, nil)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(paths)
	if err != nil {
		t.Fatal(err)
	}
	want := `[[{"type":"get_attr","value":"entries"},{"type":"index","value":{"value":{"secret":"value"},"type":["object",{"secret":"string"}]}},{"type":"get_attr","value":"secret"}],[{"type":"get_attr","value":"token"}]]`
	var gotJSON, wantJSON any
	if err = json.Unmarshal(encoded, &gotJSON); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal([]byte(want), &wantJSON); err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(gotJSON)
	b, _ := json.Marshal(wantJSON)
	if string(a) != string(b) {
		t.Fatalf("invalid state paths: %s", encoded)
	}
}

func TestExportRejectsDuplicateAddresses(t *testing.T) {
	fixture := exportFixtures(t)["custom_service"]
	resource := Resource{Type: ResourceTypeCustomService, Name: "same", RawJSON: fixture}
	if _, err := Generate([]Resource{resource, resource}, DefaultOptions()); err == nil || !strings.Contains(err.Error(), "duplicate address") {
		t.Fatalf("duplicate export accepted: %v", err)
	}
}

func TestEmptyExport(t *testing.T) {
	result, err := Generate(nil, GenerateOptions{Lineage: "empty-export"})
	if err != nil {
		t.Fatal(err)
	}
	var state map[string]json.RawMessage
	if err = json.Unmarshal(result.StateJSON, &state); err != nil {
		t.Fatal(err)
	}
	if string(state["resources"]) != "[]" || string(state["lineage"]) != `"empty-export"` || result.HCL != "" {
		t.Fatalf("invalid empty export: %s", result.StateJSON)
	}
}
