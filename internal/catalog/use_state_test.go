package catalog

import (
	"context"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestCompileUseStateForUnknown(t *testing.T) {
	for _, mode := range []string{"computed", "optional_computed"} {
		t.Run(mode, func(t *testing.T) {
			definition, spec := inferenceFixture(t)
			value := openapi3.NewStringSchema()
			spec.Components.Schemas["Envelope"].Value.Properties["data"].Value.Properties["stable"] = &openapi3.SchemaRef{Value: value}
			if mode == "optional_computed" {
				spec.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value.Properties["stable"] = &openapi3.SchemaRef{Value: value}
			}
			definition.Resources["example"].Attributes["stable"] = Attribute{Mode: mode, UseStateForUnknown: true, RequiresReplace: mode == "optional_computed"}
			compiled, err := Compile(context.Background(), definition, spec)
			if err != nil {
				t.Fatal(err)
			}
			field := inferredAttribute(t, compiled.Resources[0], "stable")
			if !field.UseStateForUnknown || field.RequiresReplace != (mode == "optional_computed") {
				t.Fatalf("state/replacement planning metadata lost: %+v", field)
			}
		})
	}
}

func TestRejectInvalidUseStateForUnknown(t *testing.T) {
	for _, test := range []struct {
		name       string
		field      Attribute
		dataSource bool
		want       string
	}{
		{"required", Attribute{Mode: "required", UseStateForUnknown: true}, false, "requires a computed or optional_computed resource field without a default"},
		{"optional", Attribute{Mode: "optional", UseStateForUnknown: true}, false, "requires a computed or optional_computed resource field without a default"},
		{"default", Attribute{Mode: "optional_computed", UseStateForUnknown: true, Default: literal(t, "default")}, false, "requires a computed or optional_computed resource field without a default"},
		{"excluded", Attribute{Exclude: true, UseStateForUnknown: true}, false, "excluded fields cannot declare Terraform behavior"},
		{"data source", Attribute{Mode: "computed", UseStateForUnknown: true}, true, "requires a computed or optional_computed resource field without a default"},
	} {
		t.Run(test.name, func(t *testing.T) {
			definition, spec := fixture(t)
			if test.dataSource {
				definition.DataSources = map[string]DataSource{"example": {
					Lookup: Lookup{Mode: "id", Attribute: "id"}, Read: *definition.Resources["example"].Operations.Read,
					Attributes: map[string]Attribute{"id": {Mode: "required"}, "name": test.field},
				}}
			} else {
				definition.Resources["example"].Attributes["name"] = test.field
			}
			if _, err := Compile(context.Background(), definition, spec); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected %q, got %v", test.want, err)
			}
		})
	}
	for _, excluded := range []bool{false, true} {
		definition, spec := nestedFieldFixture(t)
		definition.Resources["example"].Attributes["method"].Fields["linked"] = Attribute{Fields: map[string]Attribute{
			"roleIds": {UseStateForUnknown: true, Exclude: excluded},
		}}
		want := "use_state_for_unknown applies only to root fields"
		if excluded {
			want = "excluded nested fields cannot have other settings"
		}
		if _, err := Compile(context.Background(), definition, spec); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("expected %q, got %v", want, err)
		}
	}
}
