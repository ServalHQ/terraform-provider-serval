package catalog

import (
	"context"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"gopkg.in/yaml.v3"
)

func nestedFieldFixture(t *testing.T) (*Definition, *openapi3.T) {
	t.Helper()
	definition, spec := inferenceFixture(t)
	ids := openapi3.NewArraySchema().WithItems(openapi3.NewStringSchema())
	linked := openapi3.NewObjectSchema().WithProperty("roleIds", ids)
	branch := func(name string, value *openapi3.Schema) *openapi3.SchemaRef {
		return &openapi3.SchemaRef{Value: openapi3.NewObjectSchema().WithProperty(name, value).WithRequired([]string{name})}
	}
	method := openapi3.NewObjectSchema()
	method.OneOf = openapi3.SchemaRefs{branch("linked", linked), branch("manual", openapi3.NewObjectSchema())}
	read := spec.Components.Schemas["Envelope"].Value.Properties["data"].Value
	read.Properties["method"] = openapi3.NewSchemaRef("", method)
	body := spec.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value
	body.Properties["method"] = openapi3.NewSchemaRef("", method)
	definition.Resources["example"].Attributes["method"] = Attribute{RequiresReplace: true, Fields: map[string]Attribute{
		"linked": {Fields: map[string]Attribute{"roleIds": {Collection: "set", Mode: "optional_computed", Default: yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}}}},
	}}
	return definition, spec
}

func TestNestedFieldOverridesPreserveAPISchema(t *testing.T) {
	definition, spec := nestedFieldFixture(t)
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	field := inferredAttribute(t, compiled.Resources[0], "method")
	ids := field.Fields["linked"].Fields["roleIds"]
	if ids.Collection != "set" || ids.Mode != "optional_computed" || string(ids.Default) != "[]" {
		t.Fatalf("nested settings lost: %+v", ids)
	}
	if field.Type.Kind != "dynamic" || len(field.Type.Schema.OneOf) != 2 {
		t.Fatal("collection overrides changed the API union")
	}
}

func TestNestedFieldOverridesInsideCollectionObjects(t *testing.T) {
	for _, collection := range []string{"array", "map"} {
		t.Run(collection, func(t *testing.T) {
			definition, spec := nestedFieldFixture(t)
			read := spec.Components.Schemas["Envelope"].Value.Properties["data"].Value
			method := read.Properties["method"].Value
			var container *openapi3.Schema
			if collection == "array" {
				container = openapi3.NewArraySchema().WithItems(method)
			} else {
				container = openapi3.NewObjectSchema().WithAdditionalProperties(method)
			}
			read.Properties["method"] = openapi3.NewSchemaRef("", container)
			spec.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value.Properties["method"] = openapi3.NewSchemaRef("", container)
			if _, err := Compile(context.Background(), definition, spec); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRejectInvalidNestedFieldOverrides(t *testing.T) {
	for _, test := range []struct {
		name   string
		fields map[string]Attribute
		want   string
	}{
		{"missing property", map[string]Attribute{"missing": {Collection: "set"}}, "does not match an API property"},
		{"wrong casing", map[string]Attribute{"role_ids": {Collection: "set"}}, "does not match an API property"},
		{"invalid collection", map[string]Attribute{"roleIds": {Collection: "bag"}}, "collection must be list or set"},
		{"scalar child", map[string]Attribute{"roleIds": {Fields: map[string]Attribute{"missing": {Collection: "set"}}}}, "nested fields require object properties"},
		{"rename", map[string]Attribute{"roleIds": {Name: "ids"}}, "currently support only"},
		{"exclude", map[string]Attribute{"roleIds": {Exclude: true}}, "currently support only"},
		{"mode", map[string]Attribute{"roleIds": {Mode: "invalid"}}, "mode must be"},
		{"unknown computed", map[string]Attribute{"roleIds": {Mode: "optional_computed"}}, "require an explicit default"},
		{"default mode", map[string]Attribute{"roleIds": {Default: yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}}}, "defaults require optional_computed"},
		{"wrong default", map[string]Attribute{"roleIds": {Mode: "optional_computed", Default: yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "wrong"}}}, "constant does not match the API schema"},
	} {
		t.Run(test.name, func(t *testing.T) {
			definition, spec := nestedFieldFixture(t)
			definition.Resources["example"].Attributes["method"].Fields["linked"] = Attribute{Fields: test.fields}
			if _, err := Compile(context.Background(), definition, spec); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected %q, got %v", test.want, err)
			}
		})
	}
}
