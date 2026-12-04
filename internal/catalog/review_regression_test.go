package catalog

import (
	"context"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"gopkg.in/yaml.v3"
)

const reviewCatalog = `version: 1
spec: spec.yaml
resources:
  thing:
    identity: {attribute: id, import: [id]}
    fields:
      id: {mode: computed}
      name: {mode: required, requires_replace: true}
    operations:
      create:
        operation_id: CreateThing
        inputs:
          - in: body
            path: [name]
            attribute: name
            presence: {omitted: error, "null": reject, empty: reject}
        response: {status: "200", path: [data], fields: {id: [id], name: [name]}}
      read:
        operation_id: GetThing
        inputs:
          - in: path
            name: id
            attribute: id
            presence: {omitted: error, "null": reject, empty: reject}
        response: {status: "200", path: [data], fields: {id: [id], name: [name]}}
      delete:
        operation_id: DeleteThing
        inputs:
          - in: path
            name: id
            attribute: id
            presence: {omitted: error, "null": reject, empty: reject}
`

const reviewSpec = `openapi: 3.1.0
info: {title: Review fixture, version: "1"}
paths:
  /things:
    post:
      operationId: CreateThing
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
  /things/{id}:
    parameters:
      - {name: id, in: path, required: true, schema: {type: string}}
    get:
      operationId: GetThing
      responses:
        "200":
          description: success
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Envelope'}
    delete:
      operationId: DeleteThing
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
          additionalProperties: false
      additionalProperties: false
`

func reviewFixture(t *testing.T) (*Definition, *openapi3.T) {
	t.Helper()
	definition, err := Parse("review.yaml", []byte(reviewCatalog))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := openapi3.NewLoader().LoadFromData([]byte(reviewSpec))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Compile(context.Background(), definition, spec); err != nil {
		t.Fatalf("invalid baseline: %v", err)
	}
	return definition, spec
}

func TestRejectImportMissingRequiredReadInput(t *testing.T) {
	definition, spec := reviewFixture(t)
	thing := definition.Resources["thing"]
	thing.Attributes["workspace"] = Attribute{Name: "workspace_id", Mode: "required", RequiresReplace: true}
	thing.Operations.Read.Inputs = append(thing.Operations.Read.Inputs, Input{
		In: "query", Name: "workspace", Attribute: "workspace_id",
		Presence: &Presence{Omitted: "error", Null: "reject", Empty: "reject"},
	})
	thing.Operations.Read.Response.Fields["workspace_id"] = []string{"workspace"}
	thing.Operations.Create.Response.Fields["workspace_id"] = []string{"workspace"}
	thing.Operations.Create.Inputs = append(thing.Operations.Create.Inputs, Input{
		In: "body", Path: []string{"workspace"}, Attribute: "workspace_id",
		Presence: &Presence{Omitted: "error", Null: "reject", Empty: "reject"},
	})
	definition.Resources["thing"] = thing
	get := spec.Paths.Value("/things/{id}").Get
	get.Parameters = append(get.Parameters, &openapi3.ParameterRef{Value: openapi3.NewQueryParameter("workspace").WithRequired(true).WithSchema(openapi3.NewStringSchema())})
	data := spec.Components.Schemas["Envelope"].Value.Properties["data"].Value
	data.Properties["workspace"] = &openapi3.SchemaRef{Value: openapi3.NewStringSchema()}
	body := spec.Paths.Value("/things").Post.RequestBody.Value.Content["application/json"].Schema.Value
	body.Properties["workspace"] = &openapi3.SchemaRef{Value: openapi3.NewStringSchema()}
	if _, err := Compile(context.Background(), definition, spec); err == nil {
		t.Fatal("accepted import with no value for required workspace read input")
	}
}

func TestRejectExcludedRequiredCreateInput(t *testing.T) {
	definition, spec := reviewFixture(t)
	thing := definition.Resources["thing"]
	thing.Operations.Create.Inputs = nil
	thing.Attributes["name"] = Attribute{Exclude: true}
	delete(thing.Operations.Create.Response.Fields, "name")
	delete(thing.Operations.Read.Response.Fields, "name")
	definition.Resources["thing"] = thing
	if _, err := Compile(context.Background(), definition, spec); err == nil {
		t.Fatal("accepted exclusion of a required request field")
	}
}

func TestRejectDuplicateRequestBinding(t *testing.T) {
	definition, spec := reviewFixture(t)
	thing := definition.Resources["thing"]
	thing.Operations.Create.Inputs = append(thing.Operations.Create.Inputs, thing.Operations.Create.Inputs[0])
	definition.Resources["thing"] = thing
	if _, err := Compile(context.Background(), definition, spec); err == nil {
		t.Fatal("accepted duplicate write to the same request field")
	}
}

func TestRejectWriteThroughReadOnlyParent(t *testing.T) {
	definition, spec := reviewFixture(t)
	thing := definition.Resources["thing"]
	thing.Operations.Create.Inputs[0].Path = []string{"details", "name"}
	definition.Resources["thing"] = thing
	body := spec.Paths.Value("/things").Post.RequestBody.Value.Content["application/json"].Schema.Value
	details := openapi3.NewObjectSchema().WithProperty("name", openapi3.NewStringSchema())
	details.ReadOnly = true
	body.Properties = openapi3.Schemas{"details": {Value: details}}
	body.Required = nil
	if _, err := Compile(context.Background(), definition, spec); err == nil {
		t.Fatal("accepted writing a child of a read-only request object")
	}
}

func TestRejectReadThroughWriteOnlyParent(t *testing.T) {
	definition, spec := reviewFixture(t)
	data := spec.Components.Schemas["Envelope"].Value.Properties["data"].Value
	data.WriteOnly = true
	if _, err := Compile(context.Background(), definition, spec); err == nil {
		t.Fatal("accepted reading children of a write-only response object")
	}
}

func TestRejectUnrepresentedRequiredEmptyBody(t *testing.T) {
	definition, spec := reviewFixture(t)
	thing := definition.Resources["thing"]
	delete(thing.Attributes, "name")
	thing.Operations.Create.Inputs = nil
	delete(thing.Operations.Create.Response.Fields, "name")
	delete(thing.Operations.Read.Response.Fields, "name")
	definition.Resources["thing"] = thing
	body := spec.Paths.Value("/things").Post.RequestBody.Value.Content["application/json"].Schema.Value
	body.Properties = nil
	body.Required = nil
	if _, err := Compile(context.Background(), definition, spec); err == nil {
		t.Fatal("accepted a mandatory body without a binding or required-body IR metadata")
	}
}

func TestRejectDefaultContradictingEmptyPolicy(t *testing.T) {
	definition, spec := reviewFixture(t)
	thing := definition.Resources["thing"]
	attribute := thing.Attributes["name"]
	attribute.Mode = "optional_computed"
	attribute.Default = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: ""}
	thing.Attributes["name"] = attribute
	definition.Resources["thing"] = thing
	if _, err := Compile(context.Background(), definition, spec); err == nil {
		t.Fatal("accepted an empty default for an input that rejects empty values")
	}
}

func TestKnownIDAdditionalInputNotEchoed(t *testing.T) {
	definition, spec := reviewFixture(t)
	read := *definition.Resources["thing"].Operations.Read
	read.Inputs = append(read.Inputs, Input{
		In: "query", Name: "workspace", Attribute: "workspace_id",
		Presence: &Presence{Omitted: "error", Null: "reject", Empty: "reject"},
	})
	read.Response.Fields = map[string][]string{"name": {"name"}}
	definition.Resources = nil
	definition.DataSources = map[string]DataSource{
		"thing": {
			Lookup: Lookup{Mode: "id", Attribute: "id"},
			Attributes: map[string]Attribute{
				"id":        {Mode: "required"},
				"workspace": {Name: "workspace_id", Mode: "required"},
				"name":      {Mode: "computed"},
			},
			Read: read,
		},
	}
	get := spec.Paths.Value("/things/{id}").Get
	get.Parameters = append(get.Parameters, &openapi3.ParameterRef{Value: openapi3.NewQueryParameter("workspace").WithRequired(true).WithSchema(openapi3.NewStringSchema())})
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatalf("required ID and visibility scope need not be echoed in a response: %v", err)
	}
	if len(compiled.DataSources) != 1 || len(compiled.DataSources[0].Attributes) != 3 {
		t.Fatalf("unexpected compiled data source: %#v", compiled)
	}
	for _, attribute := range compiled.DataSources[0].Attributes {
		if attribute.Type == nil || attribute.Type.Kind != "string" {
			t.Fatalf("missing input-derived type for %s: %#v", attribute.Name, attribute.Type)
		}
	}
	for _, field := range compiled.DataSources[0].Read.Response.Fields {
		if field.Attribute == "workspace_id" {
			t.Fatal("compiler invented a response mapping for an input-only attribute")
		}
	}
}

func TestRejectNullPolicyForbiddenByEnum(t *testing.T) {
	definition, spec := reviewFixture(t)
	thing := definition.Resources["thing"]
	thing.Operations.Create.Inputs[0].Presence.Null = "send"
	definition.Resources["thing"] = thing
	name := spec.Paths.Value("/things").Post.RequestBody.Value.Content["application/json"].Schema.Value.Properties["name"].Value
	name.Type = &openapi3.Types{openapi3.TypeString, openapi3.TypeNull}
	name.Enum = []any{"allowed"}
	if err := spec.ValidateSchemaJSON(name, nil, openapi3.EnableJSONSchema2020()); err == nil {
		t.Fatal("invalid test fixture: enum must prohibit null despite its type")
	}
	if _, err := Compile(context.Background(), definition, spec); err == nil {
		t.Fatal("accepted null: send when the API's enum excludes null")
	}
}

func TestRejectConstantForbiddenByOpenAPI31Const(t *testing.T) {
	definition, spec := reviewFixture(t)
	thing := definition.Resources["thing"]
	delete(thing.Attributes, "name")
	delete(thing.Operations.Create.Response.Fields, "name")
	delete(thing.Operations.Read.Response.Fields, "name")
	thing.Operations.Create.Inputs[0] = Input{
		In: "body", Path: []string{"name"},
		Constant: yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "wrong"},
	}
	definition.Resources["thing"] = thing
	name := spec.Paths.Value("/things").Post.RequestBody.Value.Content["application/json"].Schema.Value.Properties["name"].Value
	name.Const = "required"
	if _, err := Compile(context.Background(), definition, spec); err == nil {
		t.Fatal("accepted a constant that violates OpenAPI 3.1 const")
	}
}

func TestRetainIntersectingNullableCompositionConstraints(t *testing.T) {
	schema := &openapi3.Schema{
		OneOf: openapi3.SchemaRefs{
			{Value: openapi3.NewStringSchema()},
			{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
		},
		AnyOf: openapi3.SchemaRefs{
			{Value: openapi3.NewIntegerSchema()},
			{Value: &openapi3.Schema{Type: &openapi3.Types{openapi3.TypeNull}}},
		},
	}
	compiled, err := projectTerraformType(schema, map[*openapi3.Schema]bool{})
	if err != nil {
		t.Fatal(err)
	}
	doc := &openapi3.T{OpenAPI: "3.1.0"}
	for _, invalid := range []any{"text", 1} {
		if err := doc.ValidateSchemaJSON(compiled.Schema, invalid, openapi3.EnableJSONSchema2020()); err == nil {
			t.Fatalf("lost intersecting constraint for %#v", invalid)
		}
	}
	if err := doc.ValidateSchemaJSON(compiled.Schema, nil, openapi3.EnableJSONSchema2020()); err != nil {
		t.Fatalf("lost valid intersection at null: %v", err)
	}
}

func TestRetainClosedObjectAllOfConstraints(t *testing.T) {
	closed := false
	base := openapi3.NewObjectSchema().WithProperty("name", openapi3.NewStringSchema())
	base.AdditionalProperties.Has = &closed
	extension := openapi3.NewObjectSchema().WithProperty("id", openapi3.NewStringSchema())
	schema := &openapi3.Schema{AllOf: openapi3.SchemaRefs{{Value: base}, {Value: extension}}}
	doc := &openapi3.T{OpenAPI: "3.1.0"}
	if err := doc.ValidateSchemaJSON(schema, map[string]any{"name": "example", "id": "example"}, openapi3.EnableJSONSchema2020()); err == nil {
		t.Fatal("invalid test fixture: the closed base must prohibit extension.id")
	}
	compiled, err := projectTerraformType(schema, map[*openapi3.Schema]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.ValidateSchemaJSON(compiled.Schema, map[string]any{"name": "example", "id": "example"}, openapi3.EnableJSONSchema2020()); err == nil {
		t.Fatal("projection lost the closed allOf base constraint")
	}
}
