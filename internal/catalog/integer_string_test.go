package catalog

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestIntegerStringRequiresExplicitInt64Schema(t *testing.T) {
	for _, test := range []struct {
		name   string
		types  openapi3.Types
		format string
		kind   string
	}{
		{"protobuf integer", openapi3.Types{"integer", "string"}, "int64", "integer"},
		{"nullable protobuf integer", openapi3.Types{"integer", "string", "null"}, "int64", "integer"},
		{"untyped union", openapi3.Types{"integer", "string"}, "", "dynamic"},
		{"non-int64 union", openapi3.Types{"integer", "string"}, "int32", "dynamic"},
		{"other variant", openapi3.Types{"integer", "string", "boolean"}, "int64", "dynamic"},
		{"ordinary integer", openapi3.Types{"integer"}, "int64", "integer"},
		{"ordinary string", openapi3.Types{"string"}, "int64", "string"},
	} {
		t.Run(test.name, func(t *testing.T) {
			schema := &openapi3.Schema{Type: &test.types, Format: test.format}
			value, err := projectTerraformType(schema, map[*openapi3.Schema]bool{})
			if err != nil || value.Kind != test.kind || value.Schema != schema {
				t.Fatalf("projection = %#v, %v", value, err)
			}
		})
	}
	loader := openapi3.NewLoader()
	spec, err := loader.LoadFromFile("../../spec/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	schema := spec.Components.Schemas["svflow.pubapimodels.WorkflowRun"].Value.Properties["parentWorkflowRunStepNumber"].Value
	value, err := projectTerraformType(schema, map[*openapi3.Schema]bool{})
	if err != nil || value.Kind != "integer" || !IntegerStringSchema(schema) {
		t.Fatalf("pinned protobuf integer = %#v, %v", value, err)
	}
}
