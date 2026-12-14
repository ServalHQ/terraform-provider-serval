package catalog

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"gopkg.in/yaml.v3"
)

const inferredCatalog = `version: 1
spec: spec.yaml
resources:
  example:
    identity: {attribute: id, import: [id]}
    fields:
      name: {requires_replace: true}
    operations:
      create:
        operation_id: CreateExample
        response: {status: "200", path: [data]}
      read:
        operation_id: GetExample
        response: {status: "200", path: [data]}
      delete:
        operation_id: DeleteExample
`

func inferenceFixture(t *testing.T) (*Definition, *openapi3.T) {
	t.Helper()
	definition, err := Parse("inference.yaml", []byte(inferredCatalog))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := openapi3.NewLoader().LoadFromData([]byte(basicSpec))
	if err != nil {
		t.Fatal(err)
	}
	return definition, spec
}

func inferredAttribute(t *testing.T, resource CompiledResource, name string) CompiledAttribute {
	t.Helper()
	for _, attribute := range resource.Attributes {
		if attribute.Name == name {
			return attribute
		}
	}
	t.Fatalf("missing inferred attribute %q", name)
	return CompiledAttribute{}
}

func TestInferFieldsAndOperationBindings(t *testing.T) {
	definition, spec := inferenceFixture(t)
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	resource := compiled.Resources[0]
	if len(resource.Attributes) != 2 {
		t.Fatalf("want both API fields, got %#v", resource.Attributes)
	}
	if id := inferredAttribute(t, resource, "id"); id.Mode != "computed" || id.Type.Kind != "string" {
		t.Fatalf("invalid identity: %#v", id)
	}
	if name := inferredAttribute(t, resource, "name"); name.Mode != "required" || !name.RequiresReplace {
		t.Fatalf("invalid create field: %#v", name)
	}
	for _, operation := range resource.Operations {
		if len(operation.Inputs) != 1 {
			t.Fatalf("%s: missing or duplicate inferred input: %#v", operation.Role, operation.Inputs)
		}
		input := operation.Inputs[0]
		if operation.Role == "create" {
			if input.In != "body" || input.Attribute != "name" || !slices.Equal(input.Path, []string{"name"}) {
				t.Fatalf("invalid create mapping: %#v", input)
			}
		} else if input.In != "path" || input.Name != "id" || input.Attribute != "id" {
			t.Fatalf("invalid %s mapping: %#v", operation.Role, input)
		}
		if operation.Response != nil && len(operation.Response.Fields) != 2 {
			t.Fatalf("%s: response fields not inferred: %#v", operation.Role, operation.Response.Fields)
		}
	}
}

func TestInferNewFieldsWithoutCatalogEnumeration(t *testing.T) {
	definition, spec := inferenceFixture(t)
	read := spec.Components.Schemas["Envelope"].Value.Properties["data"].Value
	read.Properties["createdAt"] = openapi3.NewSchemaRef("", openapi3.NewStringSchema())
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	attribute := inferredAttribute(t, compiled.Resources[0], "created_at")
	if attribute.Mode != "computed" {
		t.Fatalf("response-only field became configurable: %#v", attribute)
	}
}

func TestFieldRenameAppliesToEveryInferredBinding(t *testing.T) {
	definition, spec := inferenceFixture(t)
	resource := definition.Resources["example"]
	resource.Attributes["teamId"] = Attribute{Name: "workspace_id", RequiresReplace: true}
	definition.Resources["example"] = resource
	read := spec.Components.Schemas["Envelope"].Value.Properties["data"].Value
	read.Properties["teamId"] = openapi3.NewSchemaRef("", openapi3.NewStringSchema())
	body := spec.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value
	body.Properties["teamId"] = openapi3.NewSchemaRef("", openapi3.NewStringSchema())
	body.Required = append(body.Required, "teamId")
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	result := compiled.Resources[0]
	if attribute := inferredAttribute(t, result, "workspace_id"); attribute.Mode != "required" || !attribute.RequiresReplace {
		t.Fatalf("rename lost field settings: %#v", attribute)
	}
	for _, operation := range result.Operations {
		for _, input := range operation.Inputs {
			if slices.Equal(input.Path, []string{"teamId"}) && input.Attribute != "workspace_id" {
				t.Fatalf("unrenamed write: %#v", input)
			}
		}
		if operation.Response == nil {
			continue
		}
		if !slices.ContainsFunc(operation.Response.Fields, func(field CompiledField) bool {
			return field.Attribute == "workspace_id" && slices.Equal(field.Path, []string{"teamId"})
		}) {
			t.Fatalf("missing renamed %s response field", operation.Role)
		}
	}
}

func TestExcludedOptionalFieldHasNoBindings(t *testing.T) {
	definition, spec := inferenceFixture(t)
	resource := definition.Resources["example"]
	resource.Attributes["description"] = Attribute{Exclude: true}
	definition.Resources["example"] = resource
	read := spec.Components.Schemas["Envelope"].Value.Properties["data"].Value
	read.Properties["description"] = openapi3.NewSchemaRef("", openapi3.NewStringSchema())
	body := spec.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value
	body.Properties["description"] = openapi3.NewSchemaRef("", openapi3.NewStringSchema())
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(compiled)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(compiled.Resources[0].Attributes, func(attribute CompiledAttribute) bool { return attribute.Name == "description" }) {
		t.Fatal("excluded field exposed as an attribute")
	}
	for _, operation := range compiled.Resources[0].Operations {
		for _, input := range operation.Inputs {
			if input.Attribute == "description" {
				t.Fatalf("excluded field still writes: %s", data)
			}
		}
		if operation.Response != nil {
			for _, field := range operation.Response.Fields {
				if field.Attribute == "description" {
					t.Fatalf("excluded field still reads: %s", data)
				}
			}
		}
	}
}

func TestInferenceRejectsAmbiguousOrInvalidOverrides(t *testing.T) {
	for name, mutate := range map[string]func(*Definition, *openapi3.T){
		"unknown override": func(definition *Definition, _ *openapi3.T) {
			definition.Resources["example"].Attributes["typo"] = Attribute{Mode: "computed"}
		},
		"unknown exclusion": func(definition *Definition, _ *openapi3.T) {
			definition.Resources["example"].Attributes["typo"] = Attribute{Exclude: true}
		},
		"required exclusion": func(definition *Definition, _ *openapi3.T) {
			definition.Resources["example"].Attributes["name"] = Attribute{Exclude: true}
		},
		"identity exclusion": func(definition *Definition, _ *openapi3.T) {
			definition.Resources["example"].Attributes["id"] = Attribute{Exclude: true}
		},
		"rename collision": func(definition *Definition, _ *openapi3.T) {
			definition.Resources["example"].Attributes["name"] = Attribute{Name: "id", RequiresReplace: true}
		},
		"type mismatch": func(_ *Definition, spec *openapi3.T) {
			spec.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value.Properties["name"] = openapi3.NewSchemaRef("", openapi3.NewBoolSchema())
		},
	} {
		t.Run(name, func(t *testing.T) {
			definition, spec := inferenceFixture(t)
			mutate(definition, spec)
			if _, err := Compile(context.Background(), definition, spec); err == nil {
				t.Fatal("invalid inference accepted")
			}
		})
	}
}

func TestInferenceDoesNotMutateInputs(t *testing.T) {
	definition, spec := inferenceFixture(t)
	definitionBefore, err := yaml.Marshal(definition)
	if err != nil {
		t.Fatal(err)
	}
	specBefore, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	var first []byte
	for range 2 {
		compiled, err := Compile(context.Background(), definition, spec)
		if err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(compiled)
		if err != nil {
			t.Fatal(err)
		}
		if first != nil && !reflect.DeepEqual(first, data) {
			t.Fatal("inference depends on compilation history")
		}
		first = data
	}
	definitionAfter, _ := yaml.Marshal(definition)
	specAfter, _ := json.Marshal(spec)
	if !reflect.DeepEqual(definitionBefore, definitionAfter) || !reflect.DeepEqual(specBefore, specAfter) {
		t.Fatal("compilation mutated authored inputs")
	}
}

func TestRemovedCatalogSettingsAreRejected(t *testing.T) {
	for _, setting := range []string{"scope: {kind: organization}", "export: {enabled: false}", "attributes: {}"} {
		t.Run(setting, func(t *testing.T) {
			input := strings.Replace(inferredCatalog, "    fields:", "    "+setting+"\n    fields:", 1)
			if _, err := Parse("removed.yaml", []byte(input)); err == nil {
				t.Fatal("removed setting silently accepted")
			}
		})
	}
}

func TestInferDataSourceInputsWithoutScopeMetadata(t *testing.T) {
	definition, spec := inferenceFixture(t)
	read := *definition.Resources["example"].Operations.Read
	definition.Resources = nil
	definition.DataSources = map[string]DataSource{
		"example": {Lookup: Lookup{Mode: "id", Attribute: "id"}, Read: read},
	}
	get := spec.Paths.Value("/examples/{id}").Get
	get.Parameters = append(get.Parameters, &openapi3.ParameterRef{Value: openapi3.NewQueryParameter("workspaceId").WithRequired(true).WithSchema(openapi3.NewStringSchema())})
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	source := compiled.DataSources[0]
	if len(source.Attributes) != 3 || len(source.Read.Inputs) != 2 {
		t.Fatalf("required query context was not inferred: %#v", source)
	}
	for _, attribute := range source.Attributes {
		want := "computed"
		if attribute.Name == "id" || attribute.Name == "workspace_id" {
			want = "required"
		}
		if attribute.Mode != want || attribute.Type.Kind != "string" {
			t.Fatalf("invalid data source attribute: %#v", attribute)
		}
	}
	if slices.ContainsFunc(source.Read.Response.Fields, func(field CompiledField) bool { return field.Attribute == "workspace_id" }) {
		t.Fatal("invented API output for input-only query parameter")
	}
}

func TestExplicitNestedMappingOverridesAutomaticBodyDiscovery(t *testing.T) {
	definition, spec := inferenceFixture(t)
	resource := definition.Resources["example"]
	resource.Attributes["userIds"] = Attribute{Name: "user_ids", Collection: "set", RequiresReplace: true}
	resource.Operations.Create.Inputs = []Input{{
		In: "body", Path: []string{"members", "userIds"}, Attribute: "user_ids",
		Presence: &Presence{Omitted: "omit", Null: "reject", Empty: "send"},
	}}
	definition.Resources["example"] = resource
	users := openapi3.NewArraySchema().WithItems(openapi3.NewStringSchema())
	read := spec.Components.Schemas["Envelope"].Value.Properties["data"].Value
	read.Properties["userIds"] = openapi3.NewSchemaRef("", users)
	body := spec.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value
	body.Properties["members"] = openapi3.NewSchemaRef("", openapi3.NewObjectSchema().WithProperty("userIds", users))
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	result := compiled.Resources[0]
	if len(result.Attributes) != 3 {
		t.Fatalf("exposed an API wrapper as a second Terraform field: %#v", result.Attributes)
	}
	if attribute := inferredAttribute(t, result, "user_ids"); attribute.Collection != "set" || attribute.Type.Kind != "array" {
		t.Fatalf("nested mapped field lost collection behavior: %#v", attribute)
	}
	create := result.Operations[0]
	if len(create.Inputs) != 2 {
		t.Fatalf("nested override duplicated or erased inferred inputs: %#v", create.Inputs)
	}
	for _, input := range create.Inputs {
		if input.Attribute != "user_ids" {
			continue
		}
		if !slices.Equal(input.Path, []string{"members", "userIds"}) || len(input.Ancestors) != 2 || input.Presence.Empty != "send" {
			t.Fatalf("nested wrapper/empty-list metadata lost: %#v", input)
		}
		return
	}
	t.Fatal("missing nested member mapping")
}

func TestPinnedCatalogCoversSelectedV1Inventory(t *testing.T) {
	compiled, err := CompileFile(context.Background(), "../../terraform.yaml", Options{})
	if err != nil {
		t.Fatal(err)
	}
	wantResources := []string{
		"access_policy", "access_profile", "access_profile_grant", "access_relationship", "app_instance", "app_resource", "app_resource_role",
		"approval_procedure", "custom_service", "form", "group", "skill", "workflow", "workspace",
	}
	var resources, dataSources []string
	for _, resource := range compiled.Resources {
		resources = append(resources, resource.Name)
	}
	for _, source := range compiled.DataSources {
		dataSources = append(dataSources, source.Name)
	}
	if !slices.Equal(resources, wantResources) {
		t.Fatalf("managed resource inventory = %v, want %v", resources, wantResources)
	}
	wantDataSources := append(slices.Clone(wantResources), "access_request", "user", "workflow_run")
	wantDataSources = append(wantDataSources, "access_relationships", "app_instances", "app_resources", "app_resource_roles", "users", "groups", "workspaces", "access_policies", "custom_services", "workflows")
	wantDataSources = append(wantDataSources, "skills", "forms", "access_profiles", "access_profile_grants", "approval_procedures")
	slices.Sort(wantDataSources)
	if !slices.Equal(dataSources, wantDataSources) {
		t.Fatalf("data source inventory = %v, want %v", dataSources, wantDataSources)
	}
}

func TestInferredInputsRetainWholeRequestConstraints(t *testing.T) {
	definition, spec := inferenceFixture(t)
	resource := definition.Resources["example"]
	for _, name := range []string{"service", "customServiceId"} {
		resource.Attributes[name] = Attribute{RequiresReplace: true}
	}
	definition.Resources["example"] = resource
	body := spec.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value
	read := spec.Components.Schemas["Envelope"].Value.Properties["data"].Value
	for _, name := range []string{"service", "customServiceId"} {
		body.Properties[name] = openapi3.NewSchemaRef("", openapi3.NewStringSchema())
		read.Properties[name] = openapi3.NewSchemaRef("", openapi3.NewStringSchema())
	}
	body.OneOf = openapi3.SchemaRefs{
		{Value: &openapi3.Schema{Required: []string{"service"}}},
		{Value: &openapi3.Schema{Required: []string{"customServiceId"}}},
	}
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	requestSchema := compiled.Resources[0].Operations[0].RequestSchema
	if requestSchema != body {
		t.Fatal("compiler copied or discarded the whole request schema")
	}
	if err := spec.ValidateSchemaJSON(requestSchema, map[string]any{"name": "example", "service": "native"}, openapi3.EnableJSONSchema2020()); err != nil {
		t.Fatalf("valid selector rejected: %v", err)
	}
	for _, invalid := range []map[string]any{
		{"name": "example"},
		{"name": "example", "service": "native", "customServiceId": "custom"},
	} {
		if err := spec.ValidateSchemaJSON(requestSchema, invalid, openapi3.EnableJSONSchema2020()); err == nil {
			t.Fatalf("cross-field API constraint lost: %#v", invalid)
		}
	}
}

func TestParameterSerializationUsesLibraryDefaults(t *testing.T) {
	for _, explode := range []*bool{nil, new(false), new(true)} {
		definition, spec := inferenceFixture(t)
		read := *definition.Resources["example"].Operations.Read
		definition.Resources = nil
		definition.DataSources = map[string]DataSource{
			"example": {Lookup: Lookup{Mode: "id", Attribute: "id"}, Read: read},
		}
		parameter := openapi3.NewQueryParameter("filter").WithRequired(true).WithSchema(openapi3.NewObjectSchema().WithProperty("name", openapi3.NewStringSchema()))
		parameter.Style = "deepObject"
		parameter.Explode = explode
		spec.Paths.Value("/examples/{id}").Get.Parameters = append(spec.Paths.Value("/examples/{id}").Get.Parameters, &openapi3.ParameterRef{Value: parameter})
		method, err := parameter.SerializationMethod()
		if err != nil {
			t.Fatal(err)
		}
		compiled, err := Compile(context.Background(), definition, spec)
		if explode != nil && !*explode {
			if err == nil {
				t.Fatal("accepted a serialization mode rejected by OpenAPI validation")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, input := range compiled.DataSources[0].Read.Inputs {
			if input.Name == "filter" {
				found = true
				if input.Style != method.Style || input.Explode != method.Explode {
					t.Fatalf("serialization differs from upstream: %#v, want %#v", input, method)
				}
			}
		}
		if !found {
			t.Fatal("missing inferred filter input")
		}
	}
}

func TestExplicitReadAliasDoesNotExposeDuplicateAPIField(t *testing.T) {
	definition, spec := inferenceFixture(t)
	resource := definition.Resources["example"]
	resource.Attributes = map[string]Attribute{"displayName": {Name: "label", RequiresReplace: true}}
	resource.Operations.Create.Inputs = []Input{{In: "body", Path: []string{"name"}, Attribute: "label"}}
	resource.Operations.Read.Response.Fields = map[string][]string{"label": {"displayName"}}
	definition.Resources["example"] = resource
	read := spec.Components.Schemas["Envelope"].Value.Properties["data"].Value
	read.Properties["displayName"] = read.Properties["name"]
	delete(read.Properties, "name")
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	result := compiled.Resources[0]
	if len(result.Attributes) != 2 || inferredAttribute(t, result, "label").Mode != "required" {
		t.Fatalf("explicit read alias duplicated or lost the field: %#v", result.Attributes)
	}
	if len(result.Operations[0].Inputs) != 1 || result.Operations[0].Inputs[0].Attribute != "label" {
		t.Fatal("create binding did not follow the explicit alias")
	}
}

func TestInvalidResponseOverridesFail(t *testing.T) {
	for name, mutate := range map[string]func(*Definition){
		"unknown root path": func(definition *Definition) {
			definition.Resources["example"].Operations.Read.Response.RootFields = map[string][]string{"extra": {"missing"}}
		},
		"duplicate root mapping": func(definition *Definition) {
			response := definition.Resources["example"].Operations.Read.Response
			response.Fields = map[string][]string{"name": {"name"}}
			response.RootFields = map[string][]string{"name": {"data", "name"}}
		},
		"excluded explicit read": func(definition *Definition) {
			definition.Resources["example"].Attributes["name"] = Attribute{Exclude: true}
			definition.Resources["example"].Operations.Read.Response.Fields = map[string][]string{"name": {"name"}}
		},
		"excluded explicit write": func(definition *Definition) {
			definition.Resources["example"].Attributes["name"] = Attribute{Exclude: true}
			definition.Resources["example"].Operations.Create.Inputs = []Input{{In: "body", Path: []string{"name"}, Attribute: "name"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			definition, spec := inferenceFixture(t)
			mutate(definition)
			if _, err := Compile(context.Background(), definition, spec); err == nil {
				t.Fatal("invalid explicit response override accepted")
			}
		})
	}
}

func TestCrossFieldConstraintValidation(t *testing.T) {
	for name, fields := range map[string][]string{
		"empty":     nil,
		"single":    {"name"},
		"duplicate": {"name", "name"},
		"unknown":   {"name", "missing"},
		"computed":  {"name", "id"},
	} {
		t.Run(name, func(t *testing.T) {
			definition, spec := inferenceFixture(t)
			resource := definition.Resources["example"]
			resource.Constraints = []Constraint{{ExactlyOneOf: fields}}
			definition.Resources["example"] = resource
			if _, err := Compile(context.Background(), definition, spec); err == nil {
				t.Fatal("invalid cross-field constraint accepted")
			}
		})
	}
}

func TestRejectExactlyOneOfMultipleGuaranteedFields(t *testing.T) {
	definition, spec := inferenceFixture(t)
	resource := definition.Resources["example"]
	resource.Attributes["second"] = Attribute{RequiresReplace: true}
	resource.Constraints = []Constraint{{ExactlyOneOf: []string{"name", "second"}}}
	definition.Resources["example"] = resource
	body := spec.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value
	body.Properties["second"] = openapi3.NewSchemaRef("", openapi3.NewStringSchema())
	body.Required = append(body.Required, "second")
	read := spec.Components.Schemas["Envelope"].Value.Properties["data"].Value
	read.Properties["second"] = openapi3.NewSchemaRef("", openapi3.NewStringSchema())
	if _, err := Compile(context.Background(), definition, spec); err == nil {
		t.Fatal("accepted exactly-one constraint on two independently required fields")
	}
	body.Required = []string{"name"}
	resource.Attributes["second"] = Attribute{Mode: "optional_computed", RequiresReplace: true, Default: literal(t, "server-default")}
	definition.Resources["example"] = resource
	if _, err := Compile(context.Background(), definition, spec); err == nil {
		t.Fatal("accepted exactly-one constraint with a required field and guaranteed non-null default")
	}
}

func TestPartialWrapperMappingRejectsUnmappedOptionalSibling(t *testing.T) {
	definition, spec := inferenceFixture(t)
	resource := definition.Resources["example"]
	resource.Attributes["userIds"] = Attribute{Name: "user_ids", RequiresReplace: true}
	resource.Operations.Create.Inputs = []Input{{In: "body", Path: []string{"members", "userIds"}, Attribute: "user_ids"}}
	definition.Resources["example"] = resource
	users := openapi3.NewArraySchema().WithItems(openapi3.NewStringSchema())
	read := spec.Components.Schemas["Envelope"].Value.Properties["data"].Value
	read.Properties["userIds"] = openapi3.NewSchemaRef("", users)
	wrapper := openapi3.NewObjectSchema().WithProperty("userIds", users)
	body := spec.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value
	body.Properties["members"] = openapi3.NewSchemaRef("", wrapper)
	if _, err := Compile(context.Background(), definition, spec); err != nil {
		t.Fatalf("invalid baseline wrapper: %v", err)
	}
	wrapper.Properties["preserveExternalMembers"] = openapi3.NewSchemaRef("", openapi3.NewBoolSchema())
	if _, err := Compile(context.Background(), definition, spec); err == nil {
		t.Fatal("a new optional field was silently hidden by an existing partial wrapper mapping")
	}
}
