package catalog

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestFieldRulesValidateCanonicalValuesAndDefaults(t *testing.T) {
	text := openapi3.NewStringSchema()
	text.Enum = []any{"A", "B", "UNSPECIFIED"}
	integer := openapi3.NewIntegerSchema()
	for _, test := range []struct {
		name       string
		definition Attribute
		kind       *TerraformType
		fallback   json.RawMessage
		valid      bool
	}{
		{"canonical values", Attribute{AllowedValues: []string{"A", "B"}}, &TerraformType{Kind: "string", Schema: text}, nil, true},
		{"not API value", Attribute{AllowedValues: []string{"invented"}}, &TerraformType{Kind: "string", Schema: text}, nil, false},
		{"duplicate values", Attribute{AllowedValues: []string{"A", "A"}}, &TerraformType{Kind: "string", Schema: text}, nil, false},
		{"excluded default", Attribute{AllowedValues: []string{"A"}}, &TerraformType{Kind: "string", Schema: text}, json.RawMessage(`"B"`), false},
		{"wrong kind", Attribute{AllowedValues: []string{"A"}}, &TerraformType{Kind: "integer", Schema: integer}, nil, false},
		{"canonical minimum", Attribute{Minimum: new(int64(2))}, &TerraformType{Kind: "integer", Schema: integer}, json.RawMessage(`2`), true},
		{"below minimum default", Attribute{Minimum: new(int64(2))}, &TerraformType{Kind: "integer", Schema: integer}, json.RawMessage(`1`), false},
		{"computed rule", Attribute{Mode: "computed", Minimum: new(int64(2))}, &TerraformType{Kind: "integer", Schema: integer}, nil, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := compiler{definition: &Definition{}, spec: &openapi3.T{OpenAPI: "3.1.0"}}
			c.fieldRules("fields.example", test.definition, test.kind, test.fallback)
			if (len(c.errors) == 0) != test.valid {
				t.Fatalf("valid=%t, diagnostics=%v", test.valid, c.errors)
			}
		})
	}
}

func TestAncestorDefaultsMustSatisfyDescendantRules(t *testing.T) {
	for _, shape := range []string{"object", "list", "map", "nested default"} {
		for _, test := range []struct {
			name   string
			count  any
			status any
			valid  bool
		}{
			{"canonical", 2, "A", true},
			{"minimum", 1, "A", false},
			{"allowed values", 2, "UNSPECIFIED", false},
			{"nullable child", nil, nil, true},
		} {
			t.Run(shape+"/"+test.name, func(t *testing.T) {
				definition, spec := inferenceFixture(t)
				text := openapi3.NewStringSchema()
				text.Type = &openapi3.Types{"string", "null"}
				text.Enum = []any{"A", "UNSPECIFIED", nil}
				integer := openapi3.NewIntegerSchema()
				integer.Type = &openapi3.Types{"integer", "null"}
				object := openapi3.NewObjectSchema().WithProperty("count", integer).WithProperty("status", text)
				var schema *openapi3.Schema = object
				var value any = map[string]any{"count": test.count, "status": test.status}
				fields := map[string]Attribute{"count": {Minimum: new(int64(2))}, "status": {AllowedValues: []string{"A"}}}
				field := Attribute{Mode: "optional_computed", RequiresReplace: true, Fields: fields}
				switch shape {
				case "list":
					schema = openapi3.NewArraySchema().WithItems(object)
					value = []any{value}
				case "map":
					schema = openapi3.NewObjectSchema().WithAdditionalProperties(object)
					value = map[string]any{"row": value}
				case "nested default":
					schema = openapi3.NewObjectSchema().WithProperty("inner", object)
					field.Mode = "optional"
					field.Fields = map[string]Attribute{"inner": {Mode: "optional_computed", Default: literal(t, value), Fields: fields}}
				}
				if shape != "nested default" {
					field.Default = literal(t, value)
				}
				read := spec.Components.Schemas["Envelope"].Value.Properties["data"].Value
				body := spec.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value
				read.Properties["settings"], body.Properties["settings"] = &openapi3.SchemaRef{Value: schema}, &openapi3.SchemaRef{Value: schema}
				definition.Resources["example"].Attributes["settings"] = field
				_, err := Compile(context.Background(), definition, spec)
				if test.valid {
					if err != nil {
						t.Fatal(err)
					}
				} else if err == nil || (!strings.Contains(err.Error(), "default must satisfy minimum") && !strings.Contains(err.Error(), "default must be one of allowed_values")) {
					t.Fatalf("ancestor default bypassed descendant %s rule: %v", test.name, err)
				}
			})
		}
	}
}
