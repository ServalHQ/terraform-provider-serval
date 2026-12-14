package catalog

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

const publicationCatalog = `version: 1
resources:
  example:
    identity: {attribute: id, import: [id], import_optional: [publish]}
    fields:
      isPublished:
        name: publish
        mode: optional_computed
        default: true
        preserve_input: true
        description: Publish the saved configuration when applying changes.
    operations:
      create:
        operation_id: CreateExample
        response: {status: "200", path: [data]}
      read:
        operation_id: GetExample
        response:
          status: "200"
          path: [publishedConfiguration, data]
          null_view: empty
          path_when: {attribute: publish, value: false, path: [data]}
          root_fields: {id: [data, id]}
      update:
        operation_id: UpdateExample
        response: {status: "200", path: [data]}
      delete:
        operation_id: DeleteExample
`

func publicationFixture(t *testing.T) (*Definition, *openapi3.T) {
	t.Helper()
	definition, err := Parse("publication.yaml", []byte(publicationCatalog))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := openapi3.NewLoader().LoadFromData([]byte(basicSpec))
	if err != nil {
		t.Fatal(err)
	}
	create := spec.Paths.Value("/examples").Post
	create.RequestBody.Value.Content["application/json"].Schema.Value.Properties["isPublished"] = openapi3.NewSchemaRef("", openapi3.NewBoolSchema())
	update := *create
	update.OperationID = "UpdateExample"
	spec.Paths.Value("/examples/{id}").Put = &update
	envelope := spec.Components.Schemas["Envelope"].Value
	data := envelope.Properties["data"].Value
	data.Properties["isPublished"] = openapi3.NewSchemaRef("", openapi3.NewBoolSchema())
	envelope.Properties["publishedConfiguration"] = openapi3.NewSchemaRef("", openapi3.NewObjectSchema().WithProperty("data", data))
	return definition, spec
}

func TestCompilePreservedBooleanResponseSelection(t *testing.T) {
	definition, spec := publicationFixture(t)
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	resource := compiled.Resources[0]
	attribute := inferredAttribute(t, resource, "publish")
	if attribute.Type.Kind != "boolean" || !attribute.PreserveInput || attribute.Mode != "optional_computed" || string(attribute.Default) != "true" || attribute.Description != "Publish the saved configuration when applying changes." {
		t.Fatalf("save policy metadata lost: %#v", attribute)
	}
	if !slices.Equal(resource.Identity.ImportOptional, []string{"publish"}) || !slices.Equal(resource.Identity.Import, []string{"id"}) {
		t.Fatalf("optional import metadata lost: %#v", resource.Identity)
	}
	for _, operation := range resource.Operations {
		if operation.Role == "create" || operation.Role == "update" {
			index := slices.IndexFunc(operation.Inputs, func(input CompiledInput) bool { return input.Attribute == "publish" })
			if index < 0 || !slices.Equal(operation.Inputs[index].Path, []string{"isPublished"}) || operation.Inputs[index].Constant != nil {
				t.Fatalf("%s must bind the inferred API boolean directly: %#v", operation.Role, operation.Inputs)
			}
		}
		if operation.Response == nil {
			continue
		}
		if slices.ContainsFunc(operation.Response.Fields, func(field CompiledField) bool { return field.Attribute == "publish" }) {
			t.Fatalf("%s would replace the saved policy with API status", operation.Role)
		}
		if operation.Role == "read" {
			condition := operation.Response.PathWhen
			if condition == nil || condition.Attribute != "publish" || condition.Value || !slices.Equal(condition.Path, []string{"data"}) || condition.NullView != "" || operation.Response.NullView != "empty" {
				t.Fatalf("conditional view or independent null policy lost: %#v", operation.Response)
			}
			if !slices.ContainsFunc(operation.Response.Fields, func(field CompiledField) bool { return field.Attribute == "id" && field.FromRoot }) {
				t.Fatal("conditional views must retain root identity bindings")
			}
		}
	}
	second, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	firstJSON, _ := json.Marshal(compiled)
	secondJSON, _ := json.Marshal(second)
	if string(firstJSON) != string(secondJSON) || !reflect.DeepEqual(definition.Resources["example"].Operations.Read.Response.Fields, map[string][]string(nil)) {
		t.Fatal("compilation changed the authored mappings or produced nondeterministic output")
	}
}

func TestPreservedInputUsesRequestType(t *testing.T) {
	definition, spec := publicationFixture(t)
	spec.Components.Schemas["Envelope"].Value.Properties["data"].Value.Properties["isPublished"] = openapi3.NewSchemaRef("", openapi3.NewStringSchema())
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	if inferredAttribute(t, compiled.Resources[0], "publish").Type.Kind != "boolean" {
		t.Fatal("response status determined the configured input's type")
	}
}

func TestConditionalViewSupportsEitherBooleanAndNullPolicy(t *testing.T) {
	for _, policy := range []string{"", "error", "empty"} {
		t.Run(policy, func(t *testing.T) {
			definition, spec := publicationFixture(t)
			resource := definition.Resources["example"]
			attribute := resource.Attributes["isPublished"]
			attribute.Name = "save_changes"
			attribute.Default = literal(t, false)
			resource.Attributes["isPublished"] = attribute
			resource.Identity.ImportOptional = []string{"save_changes"}
			condition := resource.Operations.Read.Response.PathWhen
			condition.Attribute = "save_changes"
			value := true
			condition.Value = &value
			condition.NullView = policy
			resource.Operations.Read.Response.NullView = "error"
			definition.Resources["example"] = resource
			compiled, err := Compile(context.Background(), definition, spec)
			if err != nil {
				t.Fatal(err)
			}
			for _, operation := range compiled.Resources[0].Operations {
				if operation.Role == "read" && (operation.Response.PathWhen.NullView != policy || !operation.Response.PathWhen.Value || operation.Response.NullView != "error") {
					t.Fatal("conditional selection or null policy was coupled to a specific publication mode")
				}
			}
		})
	}
}

func TestRejectInvalidResponseSelection(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Definition, *openapi3.T)
		want   string
	}{
		{"missing value", func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Operations.Read.Response.PathWhen.Value = nil
		}, "explicit boolean"},
		{"missing path", func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Operations.Read.Response.PathWhen.Path = nil
		}, "explicit response path"},
		{"unknown path", func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Operations.Read.Response.PathWhen.Path = []string{"missing"}
		}, "path_when.path"},
		{"primitive view", func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Operations.Read.Response.PathWhen.Path = []string{"data", "name"}
		}, "must be an object"},
		{"unknown selector", func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Operations.Read.Response.PathWhen.Attribute = "missing"
		}, "unknown selector"},
		{"unpreserved selector", func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Operations.Read.Response.PathWhen.Attribute = "name"
		}, "preserved optional_computed boolean"},
		{"unknown null policy", func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Operations.Read.Response.PathWhen.NullView = "ignore"
		}, "null_view must be error or empty"},
		{"empty root policy", func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Operations.Read.Response.PathWhen.Path = []string{}
			d.Resources["example"].Operations.Read.Response.PathWhen.NullView = "empty"
		}, "containing response object"},
		{"missing alternate field", func(_ *Definition, s *openapi3.T) {
			s.Components.Schemas["Envelope"].Value.Properties["data"] = openapi3.NewSchemaRef("", openapi3.NewObjectSchema().WithProperty("id", openapi3.NewStringSchema()))
		}, "path_when.fields.name"},
		{"incompatible alternate field", func(_ *Definition, s *openapi3.T) {
			s.Components.Schemas["Envelope"].Value.Properties["data"] = openapi3.NewSchemaRef("", openapi3.NewObjectSchema().WithProperty("id", openapi3.NewStringSchema()).WithProperty("name", openapi3.NewIntegerSchema()))
		}, "conditional response field has an incompatible type"},
		{"write-only alternate view", func(_ *Definition, s *openapi3.T) {
			view := openapi3.NewObjectSchema().WithProperty("id", openapi3.NewStringSchema()).WithProperty("name", openapi3.NewStringSchema())
			view.WriteOnly = true
			s.Components.Schemas["Envelope"].Value.Properties["data"] = openapi3.NewSchemaRef("", view)
		}, "write-only API envelope"},
		{"write-only alternate field", func(_ *Definition, s *openapi3.T) {
			field := openapi3.NewStringSchema()
			field.WriteOnly = true
			s.Components.Schemas["Envelope"].Value.Properties["data"] = openapi3.NewSchemaRef("", openapi3.NewObjectSchema().WithProperty("id", openapi3.NewStringSchema()).WithProperty("name", field))
		}, "write-only API field"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			definition, spec := publicationFixture(t)
			test.change(definition, spec)
			if _, err := Compile(context.Background(), definition, spec); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected %q, got %v", test.want, err)
			}
		})
	}
}

func TestRejectInvalidPreservedInput(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*Definition)
		want   string
	}{
		{"computed", func(d *Definition) {
			a := d.Resources["example"].Attributes["isPublished"]
			a.Mode = "computed"
			d.Resources["example"].Attributes["isPublished"] = a
		}, "optional_computed resource field with a non-null default"},
		{"excluded", func(d *Definition) {
			a := d.Resources["example"].Attributes["isPublished"]
			a.Exclude = true
			d.Resources["example"].Attributes["isPublished"] = a
		}, "excluded fields cannot declare Terraform behavior"},
		{"response override", func(d *Definition) {
			d.Resources["example"].Operations.Read.Response.Fields = map[string][]string{"publish": {"isPublished"}}
		}, "preserved input fields cannot have response mappings"},
		{"root response override", func(d *Definition) {
			d.Resources["example"].Operations.Read.Response.RootFields["publish"] = []string{"data", "isPublished"}
		}, "preserved input fields cannot have response mappings"},
		{"missing default", func(d *Definition) {
			a := d.Resources["example"].Attributes["isPublished"]
			a.Default = literal(t, nil)
			d.Resources["example"].Attributes["isPublished"] = a
		}, "boolean default"},
	} {
		t.Run(test.name, func(t *testing.T) {
			definition, spec := publicationFixture(t)
			test.change(definition)
			if _, err := Compile(context.Background(), definition, spec); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected %q, got %v", test.want, err)
			}
		})
	}
}

func TestOptionalBooleanImportValidation(t *testing.T) {
	for _, names := range [][]string{nil, {"publish"}, {"missing"}, {"id"}, {"publish", "publish"}, {"name"}} {
		t.Run(strings.Join(names, ","), func(t *testing.T) {
			definition, spec := publicationFixture(t)
			resource := definition.Resources["example"]
			resource.Identity.ImportOptional = names
			definition.Resources["example"] = resource
			_, err := Compile(context.Background(), definition, spec)
			valid := len(names) == 0 || len(names) == 1 && names[0] == "publish"
			if valid && err != nil || !valid && (err == nil || !strings.Contains(err.Error(), "import_optional")) {
				t.Fatalf("optional import validation failed: %v", err)
			}
		})
	}
}

func TestOptionalBooleanImportRejectsCompoundIdentity(t *testing.T) {
	definition, spec := publicationFixture(t)
	resource := definition.Resources["example"]
	resource.Attributes["name"] = Attribute{Mode: "required", RequiresReplace: true}
	resource.Identity.Import = []string{"name", "id"}
	resource.Identity.ImportOptional = nil
	resource.Operations.Read.Inputs = append(resource.Operations.Read.Inputs, Input{In: "query", Name: "scope", Attribute: "name", Presence: &Presence{Omitted: "error", Null: "reject", Empty: "reject"}})
	spec.Paths.Value("/examples/{id}").Get.Parameters = openapi3.Parameters{{Value: &openapi3.Parameter{Name: "scope", In: "query", Required: true, Schema: openapi3.NewSchemaRef("", openapi3.NewStringSchema())}}}
	definition.Resources["example"] = resource
	if _, err := Compile(context.Background(), definition, spec); err != nil {
		t.Fatalf("compound import without an optional segment must remain valid: %v", err)
	}
	resource.Identity.ImportOptional = []string{"publish"}
	definition.Resources["example"] = resource
	if _, err := Compile(context.Background(), definition, spec); err == nil || !strings.Contains(err.Error(), "optional import segments require a single canonical identity import") {
		t.Fatalf("compound import with an optional segment must be rejected: %v", err)
	}
}

func TestPreservedInputsAndDescriptionsRemainRootFieldSettings(t *testing.T) {
	for _, setting := range []Attribute{{PreserveInput: true}, {Description: "Root field only"}, {Exclude: true, PreserveInput: true}, {Exclude: true, Description: "Excluded"}} {
		definition, spec := nestedFieldFixture(t)
		definition.Resources["example"].Attributes["method"].Fields["linked"] = Attribute{Fields: map[string]Attribute{"roleIds": setting}}
		if _, err := Compile(context.Background(), definition, spec); err == nil {
			t.Fatalf("nested field setting accepted: %#v", setting)
		}
	}
	definition, spec := publicationFixture(t)
	resource := definition.Resources["example"]
	resource.Operations.Read.Response = &Response{Status: "200", Path: []string{"data"}}
	definition.DataSources = map[string]DataSource{"example": {
		Lookup:     Lookup{Mode: "id", Attribute: "id"},
		Attributes: map[string]Attribute{"isPublished": {PreserveInput: true}},
		Read:       *resource.Operations.Read,
	}}
	if _, err := Compile(context.Background(), definition, spec); err == nil || !strings.Contains(err.Error(), "preserve_input requires an optional_computed resource field with a non-null default") {
		t.Fatalf("data source preservation accepted: %v", err)
	}
}

func TestPreservedInputRequiresInitializedPrimitiveWithoutSelector(t *testing.T) {
	for _, test := range []struct {
		name       string
		mode       string
		schema     *openapi3.Schema
		value      any
		hasDefault bool
		valid      bool
	}{
		{"optional without default", "optional", openapi3.NewStringSchema(), nil, false, false},
		{"required without default", "required", openapi3.NewStringSchema(), nil, false, false},
		{"optional_computed without default", "optional_computed", openapi3.NewStringSchema(), nil, false, false},
		{"null default", "optional_computed", openapi3.NewStringSchema(), nil, true, false},
		{"boolean", "optional_computed", openapi3.NewBoolSchema(), false, true, true},
		{"string", "optional_computed", openapi3.NewStringSchema(), "fallback", true, true},
		{"integer", "optional_computed", openapi3.NewIntegerSchema(), int64(17), true, true},
		{"number", "optional_computed", openapi3.NewFloat64Schema(), 1.5, true, true},
		{"array", "optional_computed", openapi3.NewArraySchema().WithItems(openapi3.NewStringSchema()), []string{}, true, false},
		{"object", "optional_computed", openapi3.NewObjectSchema().WithProperty("value", openapi3.NewStringSchema()), map[string]any{"value": "default"}, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			definition, spec := inferenceFixture(t)
			attribute := Attribute{Mode: test.mode, PreserveInput: true, RequiresReplace: true}
			if test.hasDefault {
				attribute.Default = literal(t, test.value)
			}
			definition.Resources["example"].Attributes["name"] = attribute
			spec.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value.Properties["name"] = openapi3.NewSchemaRef("", test.schema)
			compiled, err := Compile(context.Background(), definition, spec)
			if test.valid {
				if err != nil {
					t.Fatal(err)
				}
				if !inferredAttribute(t, compiled.Resources[0], "name").PreserveInput {
					t.Fatal("input preservation was lost")
				}
			} else if err == nil || !strings.Contains(err.Error(), "preserve_input") {
				t.Fatalf("expected preservation validation error, got %v", err)
			}
		})
	}
}

func TestPreservedInputChecksEveryWriteSchema(t *testing.T) {
	definition, spec := publicationFixture(t)
	body := spec.Paths.Value("/examples/{id}").Put.RequestBody.Value
	copy := *body
	copy.Content = openapi3.Content{"application/json": {Schema: openapi3.NewSchemaRef("", openapi3.NewObjectSchema().WithProperty("name", openapi3.NewStringSchema()).WithProperty("isPublished", openapi3.NewStringSchema()))}}
	spec.Paths.Value("/examples/{id}").Put.RequestBody = &openapi3.RequestBodyRef{Value: &copy}
	if _, err := Compile(context.Background(), definition, spec); err == nil || !strings.Contains(err.Error(), "incompatible with update input mapping") {
		t.Fatalf("incompatible write schema accepted: %v", err)
	}
}
