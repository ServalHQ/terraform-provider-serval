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
		{"invalid rename", map[string]Attribute{"roleIds": {Name: "Invalid"}}, "Terraform attribute name"},
		{"excluded with mode", map[string]Attribute{"roleIds": {Exclude: true, Mode: "optional"}}, "excluded nested fields cannot have other settings"},
		{"mode", map[string]Attribute{"roleIds": {Mode: "invalid"}}, "mode must be"},
		{"unknown computed", map[string]Attribute{"roleIds": {Mode: "optional_computed"}}, "require an explicit default"},
		{"default mode", map[string]Attribute{"roleIds": {Default: yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}}}, "defaults require optional_computed"},
		{"wrong default", map[string]Attribute{"roleIds": {Mode: "optional_computed", Default: yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "wrong"}}}, "constant does not match the API schema"},
		{"response default without default", map[string]Attribute{"roleIds": {Mode: "optional_computed", RequireConfiguration: true, ResponseDefault: true}}, "response_default requires"},
		{"response default mode", map[string]Attribute{"roleIds": {Mode: "optional", ResponseDefault: true, Default: yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}}}, "response_default requires"},
		{"excluded response default", map[string]Attribute{"roleIds": {Exclude: true, ResponseDefault: true}}, "excluded nested fields cannot have other settings"},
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

func TestNestedResponseDefault(t *testing.T) {
	definition, spec := nestedFieldFixture(t)
	fields := definition.Resources["example"].Attributes["method"].Fields["linked"].Fields
	ids := fields["roleIds"]
	ids.ResponseDefault = true
	fields["roleIds"] = ids
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	if !inferredAttribute(t, compiled.Resources[0], "method").Fields["linked"].Fields["roleIds"].ResponseDefault {
		t.Fatal("response default setting lost")
	}
	method := definition.Resources["example"].Attributes["method"]
	method.ResponseDefault = true
	definition.Resources["example"].Attributes["method"] = method
	if _, err := Compile(context.Background(), definition, spec); err == nil || !strings.Contains(err.Error(), "response_default applies only to nested fields") {
		t.Fatalf("root response default accepted: %v", err)
	}
}

func TestNestedExclusionsPreserveSchemaAndRejectRequiredInputs(t *testing.T) {
	for _, test := range []struct {
		name     string
		required bool
		variant  bool
	}{
		{name: "optional"}, {name: "required input", required: true}, {name: "variant", variant: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			definition, spec := nestedFieldFixture(t)
			method := definition.Resources["example"].Attributes["method"]
			if test.variant {
				method.Fields = map[string]Attribute{"linked": {Exclude: true}}
			} else {
				method.Fields = map[string]Attribute{"linked": {Fields: map[string]Attribute{"roleIds": {Exclude: true}}}}
			}
			definition.Resources["example"].Attributes["method"] = method
			body := spec.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value
			if test.required {
				copy := *body.Properties["method"].Value
				copy.OneOf = append(openapi3.SchemaRefs(nil), copy.OneOf...)
				branch := *copy.OneOf[0].Value
				branch.Properties = map[string]*openapi3.SchemaRef{"linked": {Value: openapi3.NewObjectSchema().WithProperty("roleIds", openapi3.NewArraySchema().WithItems(openapi3.NewStringSchema())).WithRequired([]string{"roleIds"})}}
				copy.OneOf[0] = &openapi3.SchemaRef{Value: &branch}
				body.Properties["method"] = &openapi3.SchemaRef{Value: &copy}
			}
			compiled, err := Compile(context.Background(), definition, spec)
			if test.required || test.variant {
				if err == nil || !strings.Contains(err.Error(), "cannot be excluded") {
					t.Fatalf("required/variant exclusion accepted: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			field := inferredAttribute(t, compiled.Resources[0], "method")
			if !field.Fields["linked"].Fields["roleIds"].Exclude {
				t.Fatal("exclusion lost")
			}
			if body.Properties["method"].Value.OneOf[0].Value.Properties["linked"].Value.Properties["roleIds"] == nil {
				t.Fatal("original API schema mutated")
			}
		})
	}
}

func TestNestedRenameMetadataAndCollisions(t *testing.T) {
	definition, spec := nestedFieldFixture(t)
	field := definition.Resources["example"].Attributes["method"]
	field.Fields["linked"] = Attribute{Name: "linked_objects", Fields: map[string]Attribute{"roleIds": {Name: "target_ids"}}}
	definition.Resources["example"].Attributes["method"] = field
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	attribute := inferredAttribute(t, compiled.Resources[0], "method")
	if attribute.Fields["linked"].Name != "linked_objects" || attribute.Fields["linked"].Fields["roleIds"].Name != "target_ids" {
		t.Fatal("nested renames lost")
	}
	field.Fields["linked"] = Attribute{Name: "manual"}
	definition.Resources["example"].Attributes["method"] = field
	if _, err := Compile(context.Background(), definition, spec); err == nil || !strings.Contains(err.Error(), "collides") {
		t.Fatalf("nested name collision accepted: %v", err)
	}
}

func TestMigrationPathsHonorNestedRenamesAndExclusions(t *testing.T) {
	shape, err := ObjectProjection(openapi3.NewObjectSchema().WithProperty("oldName", openapi3.NewObjectSchema().WithProperty("hidden", openapi3.NewStringSchema()).WithProperty("keep", openapi3.NewStringSchema())))
	if err != nil {
		t.Fatal(err)
	}
	attributes := []CompiledAttribute{{Name: "root", Type: shape, Fields: map[string]CompiledFieldOverride{"oldName": {Name: "new_name", Fields: map[string]CompiledFieldOverride{"hidden": {Exclude: true}}}}}}
	for path, want := range map[string]bool{"root.new_name.keep": true, "root.old_name.keep": false, "root.new_name.hidden": false} {
		if got := migrationPathExists(attributes, strings.Split(path, ".")); got != want {
			t.Fatalf("%s: got %t, want %t", path, got, want)
		}
	}
}
