package catalog

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestProjectedTypeKeepsLibrarySchema(t *testing.T) {
	schema := openapi3.NewArraySchema().WithItems(openapi3.NewStringSchema().WithEnum("a", "b"))
	schema.MinItems = 1
	schema.UniqueItems = true
	schema.Extensions = map[string]any{"x-future-constraint": "retained"}
	projected, err := projectTerraformType(schema, map[*openapi3.Schema]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if projected.Schema != schema || projected.Items.Schema != schema.Items.Value {
		t.Fatal("projection copied the validation schema")
	}
	encoded, err := json.Marshal(projected)
	if err != nil {
		t.Fatal(err)
	}
	var inspection map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &inspection); err != nil {
		t.Fatal(err)
	}
	libraryJSON, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	if string(inspection["schema"]) != string(libraryJSON) {
		t.Fatalf("inspection does not use the library schema: %s", encoded)
	}
	if strings.Contains(string(encoded), `"constraints"`) {
		t.Fatal("projection retained a parallel constraint representation")
	}
}

func TestNullableProjectionKeepsOriginalValidation(t *testing.T) {
	value := openapi3.NewStringSchema().WithEnum("allowed")
	null := &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}
	schema := &openapi3.Schema{OneOf: openapi3.SchemaRefs{{Value: value}, {Value: null}}}
	projected, err := projectTerraformType(schema, map[*openapi3.Schema]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if projected.Kind != "string" || projected.Schema != schema || len(projected.Schema.OneOf) != 2 {
		t.Fatalf("nullable shape lost source constraints: %#v", projected)
	}
	if value.Nullable {
		t.Fatal("projection mutated the shared component")
	}
}

func TestHeterogeneousShapesRetainDynamicSchema(t *testing.T) {
	for _, schema := range []*openapi3.Schema{
		{Type: &openapi3.Types{openapi3.TypeInteger, openapi3.TypeString}},
		{OneOf: openapi3.SchemaRefs{{Value: openapi3.NewIntegerSchema()}, {Value: openapi3.NewStringSchema()}}},
		{Type: &openapi3.Types{openapi3.TypeObject}, OneOf: openapi3.SchemaRefs{
			{Value: openapi3.NewObjectSchema().WithProperty("manual", openapi3.NewStringSchema())},
			{Value: openapi3.NewObjectSchema().WithProperty("linkedRoles", openapi3.NewArraySchema().WithItems(openapi3.NewStringSchema()))},
		}},
	} {
		projected, err := projectTerraformType(schema, map[*openapi3.Schema]bool{})
		if err != nil {
			t.Fatal(err)
		}
		if projected.Kind != "dynamic" || projected.Schema != schema {
			t.Fatalf("heterogeneous schema was coerced: %#v", projected)
		}
	}
}

func TestObjectCompositionDiscoveryPreservesConditionalRequirements(t *testing.T) {
	common := openapi3.NewObjectSchema().WithProperty("name", openapi3.NewStringSchema())
	common.Required = []string{"name"}
	service := openapi3.NewObjectSchema().WithProperty("service", openapi3.NewStringSchema())
	service.Required = []string{"service"}
	custom := openapi3.NewObjectSchema().WithProperty("customServiceId", openapi3.NewStringSchema())
	custom.Required = []string{"customServiceId"}
	choice := &openapi3.Schema{OneOf: openapi3.SchemaRefs{{Value: service}, {Value: custom}}}
	schema := &openapi3.Schema{Type: &openapi3.Types{"object"}, AllOf: openapi3.SchemaRefs{{Value: common}, {Value: choice}}}
	properties, required, err := objectProperties(schema)
	if err != nil {
		t.Fatal(err)
	}
	if len(properties) != 3 || !reflect.DeepEqual(required, []string{"name"}) {
		t.Fatalf("variant selectors became unconditionally required: %v %v", properties, required)
	}
	selected, ancestors, err := fieldSchema(schema, []string{"service"})
	if err != nil {
		t.Fatal(err)
	}
	if !selected.Type.Is("string") || ancestors[0].Required {
		t.Fatal("composed field navigation lost conditional requirement")
	}
	if len(schema.Properties) != 0 || len(schema.AllOf) != 2 {
		t.Fatal("field discovery replaced the original composition")
	}
}

func TestComposedPropertyConflictsFailInsteadOfMerging(t *testing.T) {
	schema := &openapi3.Schema{AllOf: openapi3.SchemaRefs{
		{Value: openapi3.NewObjectSchema().WithProperty("name", openapi3.NewStringSchema())},
		{Value: openapi3.NewObjectSchema().WithProperty("name", openapi3.NewIntegerSchema())},
	}}
	if _, _, err := objectProperties(schema); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("conflicting property accepted: %v", err)
	}
}

func TestComposedAncestorAccessFlags(t *testing.T) {
	branch := openapi3.NewObjectSchema().WithProperty("secret", openapi3.NewStringSchema())
	branch.WriteOnly = true
	schema := &openapi3.Schema{Type: &openapi3.Types{"object"}, AllOf: openapi3.SchemaRefs{{Value: branch}}}
	field, _, err := fieldSchema(schema, []string{"secret"})
	if err != nil {
		t.Fatal(err)
	}
	if !field.WriteOnly {
		t.Fatal("composition lost ancestor writeOnly")
	}
}

func TestDynamicProjectionRejectsRecursiveAndUnresolvedAlternatives(t *testing.T) {
	recursive := &openapi3.Schema{}
	recursive.OneOf = openapi3.SchemaRefs{{Value: openapi3.NewStringSchema()}, {Value: recursive}}
	for _, schema := range []*openapi3.Schema{
		recursive,
		{OneOf: openapi3.SchemaRefs{{Value: openapi3.NewStringSchema()}, {Ref: "#/components/schemas/missing"}}},
	} {
		if _, err := projectTerraformType(schema, map[*openapi3.Schema]bool{}); err == nil {
			t.Fatal("invalid schema graph projected successfully")
		}
	}
}

func TestRecursiveComponentReferenceUsesDynamicValue(t *testing.T) {
	step := openapi3.NewObjectSchema()
	step.Properties["fallback"] = &openapi3.SchemaRef{Ref: "#/components/schemas/Step", Value: step}
	projected, err := projectTerraformType(step, map[*openapi3.Schema]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if len(projected.Properties) != 1 || projected.Properties[0].Type.Kind != "dynamic" {
		t.Fatal("recursive component did not retain a dynamic field")
	}
	encoded, err := json.Marshal(projected)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"$ref":"#/components/schemas/Step"`) {
		t.Fatal("inspection lost the canonical recursive reference")
	}
}

func TestDifferentObjectReadWriteViewsRemainCompatible(t *testing.T) {
	write, err := projectTerraformType(openapi3.NewObjectSchema().WithProperty("name", openapi3.NewStringSchema()), map[*openapi3.Schema]bool{})
	if err != nil {
		t.Fatal(err)
	}
	read, err := projectTerraformType(openapi3.NewObjectSchema().WithProperty("name", openapi3.NewStringSchema()).WithProperty("id", openapi3.NewStringSchema()), map[*openapi3.Schema]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if !compatibleTypes(write, read) {
		t.Fatal("a computed response field made the write view incompatible")
	}
	read.Properties[1].Type.Kind = "integer"
	if compatibleTypes(write, read) {
		t.Fatal("incompatible shared property accepted")
	}
}

func TestPinnedV1ModelsHaveRepresentableShapes(t *testing.T) {
	loader := openapi3.NewLoader()
	spec, err := loader.LoadFromFile("../../spec/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"AppInstance", "Resource", "Entitlement", "AccessPolicy", "AccessProfile", "AccessProfileGrant", "Workflow", "Form", "Skill", "CustomService", "ApprovalProcedure"} {
		t.Run(name, func(t *testing.T) {
			ref := spec.Components.Schemas["svflow.pubapimodels."+name]
			if ref == nil {
				t.Fatal("missing PAPI model")
			}
			if _, err := projectTerraformType(ref.Value, map[*openapi3.Schema]bool{}); err != nil {
				t.Fatal(err)
			}
			properties, required, err := objectProperties(ref.Value)
			if err != nil {
				t.Fatal(err)
			}
			if len(properties) == 0 {
				t.Fatal("model fields were not discoverable")
			}
			if name == "AppInstance" && (properties["service"] == nil || properties["customServiceId"] == nil || slices.Contains(required, "service")) {
				t.Fatal("app instance service choice was not preserved")
			}
		})
	}
}

func TestParameterBindingsOverlayValidatedOperationParameters(t *testing.T) {
	pathParam := openapi3.NewQueryParameter("limit").WithSchema(openapi3.NewIntegerSchema())
	opParam := openapi3.NewQueryParameter("limit").WithSchema(openapi3.NewIntegerSchema())
	opParam.Description = "operation override"
	operation := indexedOperation{
		item: &openapi3.PathItem{Parameters: openapi3.Parameters{{Value: pathParam}}},
		op:   &openapi3.Operation{Parameters: openapi3.Parameters{{Value: opParam}}},
	}
	bound, err := parameters(operation)
	if err != nil {
		t.Fatal(err)
	}
	if len(bound) != 1 || bound["query:limit"] != opParam {
		t.Fatalf("operation parameter did not override path parameter: %#v", bound)
	}
}

func TestMergeTerraformShapesPropagatesNestedDynamicWithoutMutatingSchemas(t *testing.T) {
	readSchema := openapi3.NewObjectSchema().WithProperty("id", openapi3.NewStringSchema()).WithProperty("values", openapi3.NewArraySchema().WithItems(openapi3.NewStringSchema()))
	writeSchema := openapi3.NewObjectSchema().WithProperty("values", openapi3.NewArraySchema().WithItems(&openapi3.Schema{Type: &openapi3.Types{"integer", "string"}})).WithProperty("label", openapi3.NewStringSchema())
	read, err := projectTerraformType(readSchema, map[*openapi3.Schema]bool{})
	if err != nil {
		t.Fatal(err)
	}
	write, err := projectTerraformType(writeSchema, map[*openapi3.Schema]bool{})
	if err != nil {
		t.Fatal(err)
	}
	merged, err := mergeTerraformTypes(read, write)
	if err != nil {
		t.Fatal(err)
	}
	if merged.Schema != readSchema || len(merged.Properties) != 3 || merged.Properties[2].Type.Items.Kind != "dynamic" {
		t.Fatalf("lost a field view or dynamic value: %#v", merged)
	}
	if read.Properties[1].Type.Items.Kind != "string" || len(read.Properties) != 2 || len(readSchema.Properties) != 2 || len(writeSchema.Properties) != 2 {
		t.Fatal("Terraform shape merge mutated an operation binding")
	}
}

func TestDisjointObjectViewsRequireExplicitMappings(t *testing.T) {
	a, err := projectTerraformType(openapi3.NewObjectSchema().WithProperty("name", openapi3.NewStringSchema()), map[*openapi3.Schema]bool{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := projectTerraformType(openapi3.NewObjectSchema().WithProperty("label", openapi3.NewStringSchema()), map[*openapi3.Schema]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mergeTerraformTypes(a, b); err == nil {
		t.Fatal("differently named nested fields silently matched")
	}
}

func TestObjectDiscoveryRejectsPrimitiveAndMixedRoots(t *testing.T) {
	for _, schema := range []*openapi3.Schema{
		openapi3.NewStringSchema(),
		openapi3.NewArraySchema().WithItems(openapi3.NewStringSchema()),
		{Type: &openapi3.Types{"string", "null"}},
		{OneOf: openapi3.SchemaRefs{{Value: openapi3.NewStringSchema()}, {Value: openapi3.NewObjectSchema()}}},
	} {
		if _, _, err := objectProperties(schema); err == nil {
			t.Fatal("non-object root accepted as an object")
		}
	}
	for _, schema := range []*openapi3.Schema{
		{Type: &openapi3.Types{"object", "null"}},
		{OneOf: openapi3.SchemaRefs{{Value: openapi3.NewObjectSchema()}, {Value: &openapi3.Schema{Type: &openapi3.Types{"null"}}}}},
	} {
		if _, _, err := objectProperties(schema); err != nil {
			t.Fatalf("nullable object rejected: %v", err)
		}
	}
}
