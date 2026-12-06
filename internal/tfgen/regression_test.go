package tfgen

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
	resourceschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

func TestZeroInputOperationCompiles(t *testing.T) {
	text := schemaTestType("string")
	op := catalog.CompiledOperation{
		Role: "create", OperationID: "Create", Method: "POST", Path: "/v2/custom-services",
		RequestSchema: openapi3.NewObjectSchema(),
		Response:      &catalog.CompiledResponse{Status: "200", Path: []string{"data"}, Type: &catalog.TerraformType{Kind: "object"}, Fields: []catalog.CompiledField{{Attribute: "id", Path: []string{"id"}, Type: text}}},
	}
	item := entry{name: "fixture", attributes: []catalog.CompiledAttribute{{Name: "id", Mode: "computed", Type: text}}, operations: []catalog.CompiledOperation{op}}
	metadata := Metadata{"Create": {OperationID: "Create", Method: "POST", Path: op.Path, GoMethod: "SvrelayPublicv2PublicAPIServiceV2CreateCustomServiceWithBody", HasBody: true}}
	files, err := renderEntry(item, metadata)
	if err != nil {
		t.Fatal(err)
	}
	directory, err := os.MkdirTemp(".", ".review-fixture-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(directory) })
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(directory, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	command := exec.Command("go", "test", "-mod=readonly", ".")
	command.Dir = directory
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("zero-input generated operation does not compile: %v\n%s", err, output)
	}
}

func TestNestedReadOnlyPropertyRemainsComputed(t *testing.T) {
	readOnly := schemaTestType("string")
	readOnly.Schema.ReadOnly = true
	shared := &catalog.TerraformType{Kind: "object", Schema: openapi3.NewObjectSchema(), Properties: []catalog.Property{
		{Name: "serverId", Required: true, Type: readOnly},
		{Name: "name", Required: true, Type: schemaTestType("string")},
	}}
	attributes := []catalog.CompiledAttribute{{Name: "settings", Mode: "required", Type: shared}}
	operations := []catalog.CompiledOperation{{Role: "create", Inputs: []catalog.CompiledInput{{Attribute: "settings", Type: shared}}}}
	model, schema, err := RenderSchemas("fixture", false, attributes, nil, operations...)
	if err != nil {
		t.Fatal(err)
	}
	compileSchemaFixture(t, model, schema, `
func TestReadOnly(t *testing.T) {
 ctx:=context.Background()
 s:=Schema(ctx)
 if diags:=s.ValidateImplementation(ctx);diags.HasError(){t.Fatal(diags)}
 if _,diags:=customfield.StructToAttributes[Model](ctx);diags.HasError(){t.Fatal(diags)}
 settings:=s.Attributes["settings"].(schema.SingleNestedAttribute)
 serverID:=settings.Attributes["server_id"]
 if !serverID.IsComputed() || serverID.IsOptional() || serverID.IsRequired(){t.Fatal("readOnly request-schema property must be computed, because input projection omits it")}
 if !settings.Attributes["name"].IsRequired(){t.Fatal("writable create requirement was lost")}
}
`, false)
}

func TestReservedRootFieldsAreNotReportedSupported(t *testing.T) {
	for _, name := range []string{"count", "for_each", "provider", "lifecycle", "depends_on"} {
		t.Run(name, func(t *testing.T) {
			frameworkSchema := resourceschema.Schema{Attributes: map[string]resourceschema.Attribute{name: resourceschema.StringAttribute{Computed: true}}}
			if diags := frameworkSchema.ValidateImplementation(context.Background()); !diags.HasError() {
				t.Fatalf("fixture %q is not reserved in this framework version", name)
			}
			compiled := &catalog.Catalog{Resources: []catalog.CompiledResource{{Name: "fixture", Attributes: []catalog.CompiledAttribute{{Name: name, Mode: "computed", Type: schemaTestType("string")}}}}}
			capabilities, err := Capabilities(context.Background(), compiled, Metadata{})
			if err != nil {
				t.Fatal(err)
			}
			if len(capabilities) != 1 || capabilities[0].Supported {
				t.Fatalf("framework-invalid root field %q was reported supported: %+v", name, capabilities)
			}
		})
	}
}

func TestNonBodyNullCannotBeSilentlyOmitted(t *testing.T) {
	text := schemaTestType("string")
	text.Schema.Nullable = true
	for _, test := range []struct {
		name     string
		presence *catalog.CompiledPresence
		constant json.RawMessage
	}{
		{name: "send", presence: &catalog.CompiledPresence{Omitted: "omit", Null: "send", Empty: "send"}},
		{name: "clear", presence: &catalog.CompiledPresence{Omitted: "omit", Null: "clear", Empty: "send", ClearValue: json.RawMessage("null")}},
		{name: "omitted clear", presence: &catalog.CompiledPresence{Omitted: "clear", Null: "reject", Empty: "send", ClearValue: json.RawMessage("null")}},
		{name: "constant", constant: json.RawMessage("null")},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := catalog.CompiledInput{In: "query", Name: "teamId", Attribute: "workspace_id", Type: text, Presence: test.presence, Constant: test.constant}
			if len(input.Constant) != 0 {
				input.Attribute = ""
			}
			op := catalog.CompiledOperation{Role: "read", OperationID: "List", Method: "GET", Path: "/v2/custom-services", Inputs: []catalog.CompiledInput{input}}
			item := entry{name: "fixture", attributes: []catalog.CompiledAttribute{{Name: "workspace_id", Mode: "optional", Type: text}}, operations: []catalog.CompiledOperation{op}}
			metadata := Metadata{"List": {OperationID: "List", Method: "GET", Path: op.Path, GoMethod: "SvrelayPublicv2PublicAPIServiceV2ListCustomServices", ParamsType: "SvrelayPublicv2PublicAPIServiceV2ListCustomServicesParams", Parameters: []ParameterMetadata{{In: "query", Name: "teamId", GoName: "TeamId", GoType: "*string"}}}}
			_, err := renderEntry(item, metadata)
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), "null") {
				t.Fatalf("unrepresentable null policy must fail generation: %v", err)
			}
		})
	}
}

func TestNestedAttributeNamesUseFrameworkValidation(t *testing.T) {
	for _, dataSource := range []bool{false, true} {
		for _, name := range []string{"bad.name", "bad-name", "count", "for_each"} {
			object := &catalog.TerraformType{Kind: "object", Schema: openapi3.NewObjectSchema(), Properties: []catalog.Property{{Name: name, Type: schemaTestType("string")}}}
			model, schema, err := RenderSchemas("fixture", dataSource, []catalog.CompiledAttribute{{Name: "settings", Mode: "computed", Type: object}}, nil)
			if strings.HasPrefix(name, "bad") {
				if err == nil || model != nil || schema != nil || !strings.Contains(err.Error(), "settings") {
					t.Fatalf("invalid nested name %q was accepted: %v", name, err)
				}
			} else if err != nil {
				t.Fatalf("root-reserved name %q must be accepted when nested: %v", name, err)
			}
		}
	}
}
