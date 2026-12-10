package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"gopkg.in/yaml.v3"
)

const basicCatalog = `version: 1
spec: spec.yaml
resources:
  example:
    identity: {attribute: id, import: [id]}
    fields:
      id: {mode: computed}
      name: {mode: required, requires_replace: true}
    operations:
      create:
        operation_id: CreateExample
        inputs:
          - in: body
            path: [name]
            attribute: name
            presence: {omitted: error, "null": reject, empty: reject}
        response: {status: "200", path: [data], fields: {id: [id], name: [name]}}
      read:
        operation_id: GetExample
        inputs:
          - in: path
            name: id
            attribute: id
            presence: {omitted: error, "null": reject, empty: reject}
        response: {status: "200", path: [data], fields: {id: [id], name: [name]}}
      delete:
        operation_id: DeleteExample
        inputs:
          - in: path
            name: id
            attribute: id
            presence: {omitted: error, "null": reject, empty: reject}
`

const basicSpec = `openapi: 3.1.0
info: {title: Catalog fixture, version: "1"}
paths:
  /examples:
    post:
      operationId: CreateExample
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              required: [name]
              properties:
                name: {type: string}
              additionalProperties: false
      responses:
        "200":
          description: success
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Envelope'}
  /examples/{id}:
    parameters:
      - {name: id, in: path, required: true, schema: {type: string}}
    get:
      operationId: GetExample
      responses:
        "200":
          description: success
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Envelope'}
    delete:
      operationId: DeleteExample
      responses:
        "200": {description: success}
components:
  schemas:
    Envelope:
      type: object
      properties:
        data:
          type: object
          properties:
            id: {type: string}
            name: {type: string}
`

func fixture(t *testing.T) (*Definition, *openapi3.T) {
	t.Helper()
	definition, err := Parse("fixture.yaml", []byte(basicCatalog))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := openapi3.NewLoader().LoadFromData([]byte(basicSpec))
	if err != nil {
		t.Fatal(err)
	}
	return definition, spec
}

func literal(t *testing.T, value any) yaml.Node {
	t.Helper()
	var node yaml.Node
	if err := node.Encode(value); err != nil {
		t.Fatal(err)
	}
	return node
}

func TestCompileDeterministicResolvedCatalog(t *testing.T) {
	definition, spec := fixture(t)
	first, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := json.Marshal(first)
	b, _ := json.Marshal(second)
	if string(a) != string(b) {
		t.Fatal("compilation is not deterministic")
	}
	resource := first.Resources[0]
	if resource.Name != "example" || len(resource.Operations) != 3 || resource.Operations[0].Method != "POST" || resource.Operations[1].Path != "/examples/{id}" {
		t.Fatalf("incorrect operation metadata: %#v", resource)
	}
	if resource.Attributes[1].Name != "name" || !resource.Attributes[1].RequiresReplace || resource.Attributes[1].Type.Kind != "string" {
		t.Fatalf("incorrect attribute metadata: %#v", resource.Attributes)
	}
}

func TestStrictCatalogParsing(t *testing.T) {
	for name, input := range map[string]string{
		"unknown root":     basicCatalog + "unknown: true\n",
		"unknown nested":   strings.Replace(basicCatalog, "mode: computed", "mode: computed, typo: true", 1),
		"duplicate root":   basicCatalog + "version: 1\n",
		"duplicate nested": strings.Replace(basicCatalog, "mode: computed", "mode: computed, mode: optional", 1),
		"extra document":   basicCatalog + "---\nversion: 1\n",
		"anchor":           strings.Replace(basicCatalog, "identity: {", "identity: &identity {", 1),
		"nonstring key":    "1: true\n",
		"empty":            "",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse("bad.yaml", []byte(input)); err == nil {
				t.Fatal("expected strict parse failure")
			}
		})
	}
}

func TestCompileRejectsInvalidBindings(t *testing.T) {
	tests := map[string]func(*Definition, *openapi3.T){
		"version":           func(d *Definition, _ *openapi3.T) { d.Version = 2 },
		"missing operation": func(d *Definition, _ *openapi3.T) { d.Resources["example"].Operations.Create.OperationID = "Missing" },
		"suffix operation":  func(d *Definition, _ *openapi3.T) { d.Resources["example"].Operations.Create.OperationID = "Example" },
		"field": func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Operations.Create.Inputs[0].Path = []string{"missing"}
		},
		"parameter": func(d *Definition, _ *openapi3.T) { d.Resources["example"].Operations.Read.Inputs[0].Name = "missing" },
		"presence": func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Operations.Create.Inputs[0].Presence = &Presence{Omitted: "invalid", Null: "reject", Empty: "send"}
		},
		"required omission": func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Operations.Create.Inputs[0].Presence.Omitted = "omit"
		},
		"null": func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Operations.Create.Inputs[0].Presence.Null = "send"
		},
		"missing clear sentinel": func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Operations.Create.Inputs[0].Presence.Null = "clear"
		},
		"wrong clear sentinel": func(d *Definition, _ *openapi3.T) {
			p := d.Resources["example"].Operations.Create.Inputs[0].Presence
			p.Null = "clear"
			p.ClearValue = literal(t, 1)
		},
		"constant and attribute": func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Operations.Create.Inputs[0].Constant = literal(t, true)
		},
		"missing replacement": func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Attributes["name"] = Attribute{Mode: "required"}
		},
		"optional required input": func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Attributes["name"] = Attribute{Mode: "optional", RequiresReplace: true}
		},
		"wrong collection": func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Attributes["name"] = Attribute{Mode: "required", RequiresReplace: true, Collection: "set"}
		},
		"delete constant identity": func(d *Definition, _ *openapi3.T) {
			input := &d.Resources["example"].Operations.Delete.Inputs[0]
			input.Attribute = ""
			input.Constant = literal(t, "other")
			input.Presence = nil
		},
		"compound import": func(d *Definition, _ *openapi3.T) {
			r := d.Resources["example"]
			r.Identity.Import = []string{"id", "name"}
			d.Resources["example"] = r
		},
		"mismatched type": func(_ *Definition, s *openapi3.T) {
			s.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value.Properties["name"] = openapi3.NewSchemaRef("", openapi3.NewIntegerSchema())
		},
		"invalid required path": func(_ *Definition, s *openapi3.T) {
			s.Paths.Value("/examples/{id}").Parameters[0].Value.Required = false
		},
		"duplicate operations": func(_ *Definition, s *openapi3.T) { s.Paths.Value("/examples/{id}").Delete.OperationID = "GetExample" },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			d, s := fixture(t)
			mutate(d, s)
			if _, err := Compile(context.Background(), d, s); err == nil {
				t.Fatal("expected compilation failure")
			}
		})
	}
}

func TestSemanticDiagnosticLocation(t *testing.T) {
	d, s := fixture(t)
	d.Resources["example"].Operations.Create.Inputs[0].Path = []string{"unknown"}
	_, err := Compile(context.Background(), d, s)
	var diagnostics Diagnostics
	if !errors.As(err, &diagnostics) {
		t.Fatalf("expected diagnostics, got %v", err)
	}
	if !slices.ContainsFunc(diagnostics, func(d Diagnostic) bool {
		return d.Filename == "fixture.yaml" && d.Path == "resources.example.operations.create.inputs[0].path" && d.Line > 1 && d.Column > 0
	}) {
		t.Fatalf("missing source diagnostic: %v", err)
	}
}

func TestTypedDefaultsAndClearSentinel(t *testing.T) {
	d, s := fixture(t)
	d.Resources["example"].Attributes["name"] = Attribute{Mode: "optional_computed", RequiresReplace: true, Sensitive: true, Default: literal(t, "default-name")}
	presence := d.Resources["example"].Operations.Create.Inputs[0].Presence
	presence.Null = "clear"
	presence.ClearValue = literal(t, "")
	compiled, err := Compile(context.Background(), d, s)
	if err != nil {
		t.Fatal(err)
	}
	attribute := compiled.Resources[0].Attributes[1]
	if !attribute.Sensitive || string(attribute.Default) != `"default-name"` || string(compiled.Resources[0].Operations[0].Inputs[0].Presence.ClearValue) != `""` {
		t.Fatal("default or clear metadata lost")
	}
	d.Resources["example"].Attributes["name"] = Attribute{Mode: "optional_computed", RequiresReplace: true, Default: literal(t, "")}
	if _, err := Compile(context.Background(), d, s); err == nil {
		t.Fatal("empty default must respect empty: reject")
	}
}

func TestOmittedClearRequiresOrdinaryOptionalAttribute(t *testing.T) {
	for _, test := range []struct {
		name        string
		mode        string
		withDefault bool
		valid       bool
	}{
		{"optional", "optional", false, true},
		{"optional computed", "optional_computed", false, false},
		{"defaulted optional computed", "optional_computed", true, false},
		{"required", "required", false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			d, s := fixture(t)
			attribute := Attribute{Mode: test.mode, RequiresReplace: true}
			if test.withDefault {
				attribute.Default = literal(t, "default-name")
			}
			d.Resources["example"].Attributes["name"] = attribute
			body := s.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value
			body.Required = nil
			presence := d.Resources["example"].Operations.Create.Inputs[0].Presence
			presence.Omitted = "clear"
			presence.ClearValue = literal(t, "")
			_, err := Compile(context.Background(), d, s)
			if test.valid {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "omitted: clear requires an ordinary optional attribute") {
				t.Fatalf("unsafe clearing contract accepted: %v", err)
			}
		})
	}
}

func TestConstantsPreserveIntegerPrecision(t *testing.T) {
	d, s := fixture(t)
	maximum := float64(9007199254740992)
	schema := openapi3.NewIntegerSchema()
	schema.Max = &maximum
	s.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value.Properties["revision"] = openapi3.NewSchemaRef("", schema)
	create := d.Resources["example"].Operations.Create
	create.Inputs = append(create.Inputs, Input{In: "body", Path: []string{"revision"}, Constant: literal(t, int64(9007199254740993))})
	if _, err := Compile(context.Background(), d, s); err == nil {
		t.Fatal("integer above the bound was rounded into range")
	}
	create.Inputs[1].Constant = literal(t, int64(9007199254740992))
	compiled, err := Compile(context.Background(), d, s)
	if err != nil {
		t.Fatal(err)
	}
	if string(compiled.Resources[0].Operations[0].Inputs[1].Constant) != "9007199254740992" {
		t.Fatal("constant representation changed")
	}
}

func TestPublishedBindingsAreGeneric(t *testing.T) {
	d, s := fixture(t)
	s.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value.Properties["isPublished"] = openapi3.NewSchemaRef("", openapi3.NewBoolSchema())
	create := d.Resources["example"].Operations.Create
	create.Inputs = append(create.Inputs, Input{In: "body", Path: []string{"isPublished"}, Constant: literal(t, true)})
	parameter := openapi3.NewQueryParameter("view")
	parameter.Schema = openapi3.NewSchemaRef("", openapi3.NewStringSchema().WithEnum("published", "draft"))
	s.Paths.Value("/examples/{id}").Get.Parameters = append(s.Paths.Value("/examples/{id}").Get.Parameters, &openapi3.ParameterRef{Value: parameter})
	read := d.Resources["example"].Operations.Read
	read.Inputs = append(read.Inputs, Input{In: "query", Name: "view", Constant: literal(t, "published")})
	compiled, err := Compile(context.Background(), d, s)
	if err != nil {
		t.Fatal(err)
	}
	if string(compiled.Resources[0].Operations[0].Inputs[1].Constant) != "true" || string(compiled.Resources[0].Operations[1].Inputs[1].Constant) != `"published"` {
		t.Fatal("published metadata not retained")
	}
	read.Inputs[1].Constant = literal(t, "invalid")
	if _, err := Compile(context.Background(), d, s); err == nil {
		t.Fatal("selector enum must be validated")
	}
}

func TestNestedRequiredCoverage(t *testing.T) {
	d, s := fixture(t)
	body := s.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value
	parent := openapi3.NewObjectSchema().WithProperty("first", openapi3.NewStringSchema()).WithProperty("second", openapi3.NewStringSchema())
	parent.Required = []string{"first", "second"}
	body.Properties["details"] = openapi3.NewSchemaRef("", parent)
	d.Resources["example"].Attributes["details"] = Attribute{Exclude: true}
	if _, err := Compile(context.Background(), d, s); err != nil {
		t.Fatalf("unmaterialized optional parent must not require children: %v", err)
	}
	delete(d.Resources["example"].Attributes, "details")
	create := d.Resources["example"].Operations.Create
	create.Inputs = append(create.Inputs, Input{In: "body", Path: []string{"details", "first"}, Constant: literal(t, "present")})
	if _, err := Compile(context.Background(), d, s); err == nil {
		t.Fatal("materialized object must cover all required children")
	}
	create.Inputs = append(create.Inputs, Input{In: "body", Path: []string{"details", "second"}, Constant: literal(t, "present")})
	if _, err := Compile(context.Background(), d, s); err != nil {
		t.Fatal(err)
	}
}

func TestConditionalConstantCannotSatisfyRequiredNestedField(t *testing.T) {
	for _, required := range []bool{false, true} {
		t.Run(map[bool]string{false: "optional_leaf", true: "required_leaf"}[required], func(t *testing.T) {
			d, s := fixture(t)
			body := s.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value
			parent := openapi3.NewObjectSchema().WithProperty("reason", openapi3.NewStringSchema()).WithProperty("enabled", openapi3.NewBoolSchema())
			parent.Required = []string{"reason"}
			if required {
				parent.Required = append(parent.Required, "enabled")
			}
			body.Properties["details"] = openapi3.NewSchemaRef("", parent)
			create := d.Resources["example"].Operations.Create
			create.Inputs = append(create.Inputs,
				Input{In: "body", Path: []string{"details", "reason"}, Constant: literal(t, "manual")},
				Input{In: "body", Path: []string{"details", "enabled"}, Constant: literal(t, true), When: &InputCondition{Attribute: "name", State: "null"}},
			)
			_, err := Compile(context.Background(), d, s)
			if required {
				if err == nil || !strings.Contains(err.Error(), "conditions require an optional body constant input") {
					t.Fatalf("conditional constant cannot guarantee a required child of an optional parent: %v", err)
				}
			} else if err != nil {
				t.Fatalf("conditional optional sibling should remain supported: %v", err)
			}
		})
	}
}

func TestShapeMetadataAndUnsupportedShapes(t *testing.T) {
	schema := openapi3.NewArraySchema().WithItems(openapi3.NewStringSchema().WithEnum("a", "b"))
	schema.MinItems = 1
	schema.UniqueItems = true
	kind, err := projectTerraformType(schema, map[*openapi3.Schema]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if kind.Kind != "array" || !slices.Equal(kind.Items.Schema.Enum, []any{"a", "b"}) || !kind.Schema.UniqueItems || kind.Schema.MinItems != 1 {
		t.Fatalf("constraints lost: %#v", kind)
	}
	for name, modify := range map[string]func(*openapi3.Schema){
		"tuple": func(s *openapi3.Schema) {
			s.PrefixItems = openapi3.SchemaRefs{openapi3.NewSchemaRef("", openapi3.NewStringSchema())}
		},
		"dependent": func(s *openapi3.Schema) { s.DependentRequired = map[string][]string{"a": {"b"}} },
		"recursive": func(s *openapi3.Schema) { s.Items = openapi3.NewSchemaRef("", s) },
	} {
		t.Run(name, func(t *testing.T) {
			s := openapi3.NewArraySchema().WithItems(openapi3.NewStringSchema())
			modify(s)
			if _, err := projectTerraformType(s, map[*openapi3.Schema]bool{}); err == nil {
				t.Fatal("unsupported shape accepted")
			}
		})
	}
}

func TestCompileCancellation(t *testing.T) {
	d, s := fixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Compile(ctx, d, s); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestConditionalConstants(t *testing.T) {
	for _, tc := range []struct {
		name, state, attribute string
		invalid                bool
	}{
		{"null", "null", "name", false}, {"empty", "empty", "name", false}, {"bad_state", "value", "name", true}, {"missing", "null", "missing", true}, {"computed", "null", "id", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			definition, spec := fixture(t)
			spec.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value.Properties["clearName"] = &openapi3.SchemaRef{Value: openapi3.NewBoolSchema()}
			definition.Resources["example"].Operations.Create.Inputs = append(definition.Resources["example"].Operations.Create.Inputs, Input{In: "body", Path: []string{"clearName"}, Constant: literal(t, true), When: &InputCondition{Attribute: tc.attribute, State: tc.state}})
			_, err := Compile(context.Background(), definition, spec)
			if (err != nil) != tc.invalid {
				t.Fatalf("conditional constant: %v", err)
			}
		})
	}
}

func TestConditionalConstantCannotBeOnlyRequiredParentInput(t *testing.T) {
	d, s := fixture(t)
	body := s.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value
	body.Properties["details"] = openapi3.NewSchemaRef("", openapi3.NewObjectSchema().WithProperty("enabled", openapi3.NewBoolSchema()))
	body.Required = append(body.Required, "details")
	d.Resources["example"].Operations.Create.Inputs = append(d.Resources["example"].Operations.Create.Inputs, Input{In: "body", Path: []string{"details", "enabled"}, Constant: literal(t, true), When: &InputCondition{Attribute: "name", State: "null"}})
	if _, err := Compile(context.Background(), d, s); err == nil || !strings.Contains(err.Error(), "conditions require an optional body constant input") {
		t.Fatalf("conditional field cannot guarantee its required parent: %v", err)
	}
}
