package tfgen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
)

func schemaTestType(kind string) *catalog.TerraformType {
	return &catalog.TerraformType{Kind: kind, Schema: &openapi3.Schema{Type: &openapi3.Types{kind}}}
}

func TestIdentityDescriptionFallbackPreservesAPIMetadata(t *testing.T) {
	for _, test := range []struct {
		name, attribute, input, expected string
	}{
		{name: "fallback", expected: "The ID of the object."},
		{name: "input", input: "Public lookup identifier.", expected: "Public lookup identifier."},
		{name: "attribute", attribute: "Public object identifier.", input: "Public lookup identifier.", expected: "Public object identifier."},
	} {
		t.Run(test.name, func(t *testing.T) {
			attribute, input := schemaTestType("string"), schemaTestType("string")
			attribute.Schema.Description, input.Schema.Description = test.attribute, test.input
			attributes := []catalog.CompiledAttribute{{Name: "object_id", Mode: "required", Type: attribute}, {Name: "name", Mode: "computed", Type: schemaTestType("string")}}
			_, schema, err := renderSchemas("fixture", true, "object_id", attributes, nil, catalog.CompiledOperation{Role: "read", Inputs: []catalog.CompiledInput{{Attribute: "object_id", Type: input}}})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(schema), fmt.Sprintf("MarkdownDescription: %q", test.expected)) || strings.Count(string(schema), "MarkdownDescription:") != 1 {
				t.Fatalf("identity description was not preserved: %s", schema)
			}
			if attribute.Schema.Description != test.attribute || input.Schema.Description != test.input {
				t.Fatal("schema generation mutated shared OpenAPI metadata")
			}
		})
	}
}

func TestRenderSchemasFrameworkIntegrity(t *testing.T) {
	text := schemaTestType("string")
	text.Schema.Description = "A value with `markup`, quotes \" and a newline.\nSecond line."
	readObject := &catalog.TerraformType{Kind: "object", Schema: openapi3.NewObjectSchema(), Properties: []catalog.Property{
		{Name: "targetId", Type: text},
		{Name: "serverOnly", Type: schemaTestType("boolean")},
	}}
	writeObject := &catalog.TerraformType{Kind: "object", Schema: openapi3.NewObjectSchema(), Properties: []catalog.Property{{Name: "targetId", Required: true, Type: text}}}
	list := &catalog.TerraformType{Kind: "array", Schema: openapi3.NewArraySchema(), Items: readObject}
	writeList := &catalog.TerraformType{Kind: "array", Schema: openapi3.NewArraySchema(), Items: writeObject}
	values := []catalog.CompiledAttribute{
		{Name: "id", Mode: "computed", Type: text},
		{Name: "name", Mode: "required", RequiresReplace: true, Sensitive: true, Type: text},
		{Name: "label", Mode: "optional_computed", Default: json.RawMessage(`"default"`), Type: text},
		{Name: "enabled", Mode: "optional_computed", Default: json.RawMessage(`false`), Type: schemaTestType("boolean")},
		{Name: "quantity", Mode: "optional_computed", Default: json.RawMessage(`9007199254740993`), Type: schemaTestType("integer")},
		{Name: "retries", Mode: "optional_computed", Default: json.RawMessage(`1e3`), Type: schemaTestType("integer")},
		{Name: "ratio", Mode: "optional", Type: schemaTestType("number")},
		{Name: "left", Mode: "optional", Type: text},
		{Name: "right", Mode: "optional", Type: text},
		{Name: "settings", Mode: "optional", Type: readObject},
		{Name: "items", Mode: "optional", Type: list},
		{Name: "members", Mode: "optional", Collection: "set", RequiresReplace: true, Type: list},
		{Name: "labels", Mode: "optional", Type: &catalog.TerraformType{Kind: "object", AdditionalProperties: text}},
		{Name: "objects", Mode: "optional", Type: &catalog.TerraformType{Kind: "object", AdditionalProperties: readObject}},
	}
	operations := []catalog.CompiledOperation{{Role: "create", Inputs: []catalog.CompiledInput{
		{Attribute: "settings", Type: writeObject},
		{Attribute: "items", Type: writeList},
		{Attribute: "members", Type: writeList},
		{Attribute: "objects", Type: &catalog.TerraformType{Kind: "object", AdditionalProperties: writeObject}},
	}}}
	constraints := []catalog.Constraint{{ExactlyOneOf: []string{"left", "right"}}}
	model, schema, err := RenderSchemas("fixture", false, values, constraints, operations...)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(model, []byte("TargetID")) || !bytes.Contains(model, []byte(`tfsdk:"target_id" json:"targetId"`)) {
		t.Fatalf("nested model lost API/Terraform names:\n%s", model)
	}
	for _, expected := range []string{"stringplanmodifier.RequiresReplace()", "setplanmodifier.RequiresReplace()", "Sensitive:", "int64default.StaticInt64(9007199254740993)", "int64default.StaticInt64(1000)", "resourcevalidator.ExactlyOneOf"} {
		if !strings.Contains(strings.ReplaceAll(string(schema), "\t", ""), expected) && !strings.Contains(string(schema), expected) {
			t.Fatalf("missing %s:\n%s", expected, schema)
		}
	}
	compileSchemaFixture(t, model, schema, `
func TestGenerated(t *testing.T) {
 ctx := context.Background()
 s := Schema(ctx)
 if diags := s.ValidateImplementation(ctx); diags.HasError() { t.Fatal(diags) }
 fromModel, diags := customfield.StructToAttributes[Model](ctx)
 if diags.HasError() { t.Fatal(diags) }
 fromSchema := Attributes(ctx)
 if len(fromModel) != len(fromSchema) { t.Fatal("model/schema field counts differ") }
 for name, value := range fromModel { if !value.Equal(fromSchema[name]) { t.Fatalf("type mismatch for %s: %s != %s", name, value, fromSchema[name]) } }
 settings := s.Attributes["settings"].(schema.SingleNestedAttribute)
 if !settings.Attributes["server_only"].IsComputed() || settings.Attributes["server_only"].IsOptional() { t.Fatal("read-only field must be computed") }
 if !settings.Attributes["target_id"].IsRequired() { t.Fatal("create requirement was lost") }
 if len(ConfigValidators(ctx)) != 1 { t.Fatal("missing constraint") }
}
`, false)
	secondModel, secondSchema, err := RenderSchemas("fixture", false, values, constraints, operations...)
	if err != nil || !bytes.Equal(model, secondModel) || !bytes.Equal(schema, secondSchema) {
		t.Fatalf("rendering is not deterministic: %v", err)
	}
}

func TestRenderDataSourceNestedOutputsAreComputed(t *testing.T) {
	text := schemaTestType("string")
	object := &catalog.TerraformType{Kind: "object", Properties: []catalog.Property{{Name: "serverId", Required: true, Type: text}}}
	model, schema, err := RenderSchemas("fixture", true, []catalog.CompiledAttribute{{Name: "id", Mode: "required", Type: text}, {Name: "result", Mode: "computed", Type: object}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	compileSchemaFixture(t, model, schema, `
func TestGenerated(t *testing.T) {
 ctx := context.Background()
 s := Schema(ctx)
 if diags := s.ValidateImplementation(ctx); diags.HasError() { t.Fatal(diags) }
 modelTypes, diags := customfield.StructToAttributes[Model](ctx)
 if diags.HasError() { t.Fatal(diags) }
 for name, value := range modelTypes { if !value.Equal(Attributes(ctx)[name]) { t.Fatal(name) } }
 result := s.Attributes["result"].(schema.SingleNestedAttribute)
 if !result.Attributes["server_id"].IsComputed() || result.Attributes["server_id"].IsRequired() { t.Fatal("data-source child must be computed") }
}
`, true)
}

const schemaProtocolFixture = `
type fixtureProvider struct{}
func (fixtureProvider) Metadata(_ context.Context,_ provider.MetadataRequest,response *provider.MetadataResponse){response.TypeName="fixture"}
func (fixtureProvider) Schema(context.Context,provider.SchemaRequest,*provider.SchemaResponse){}
func (fixtureProvider) Configure(context.Context,provider.ConfigureRequest,*provider.ConfigureResponse){}
func (fixtureProvider) Resources(context.Context)[]func()resource.Resource{
 return []func()resource.Resource{func()resource.Resource{return tfruntime.NewResource[Model](nil,tfruntime.ResourceDefinition[Model]{Name:"object",Schema:Schema,Validators:ConfigValidators,Identity:"id"})}}
}
func (fixtureProvider) DataSources(context.Context)[]func()datasource.DataSource{return nil}
func assertProtocolDiagnostics(t *testing.T,diagnostics []*tfprotov6.Diagnostic,invalid bool){
 t.Helper();hasError:=false
 for _,diagnostic:=range diagnostics{hasError=hasError||diagnostic.Severity==tfprotov6.DiagnosticSeverityError}
 if hasError!=invalid{t.Fatalf("invalid=%t diagnostics=%v",invalid,diagnostics)}
}
`

func compileSchemaFixture(t *testing.T, model, schema []byte, checks string, dataSource bool, extraImports ...string) {
	t.Helper()
	for name, source := range map[string][]byte{"model.go": model, "schema.go": schema} {
		if _, err := parser.ParseFile(token.NewFileSet(), name, source, parser.AllErrors); err != nil {
			t.Fatalf("invalid generated Go: %v", err)
		}
	}
	directory, err := os.MkdirTemp(".", ".schema-fixture-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(directory) })
	schemaKind := "resource"
	if dataSource {
		schemaKind = "datasource"
	}
	var imports []string
	for _, path := range extraImports {
		imports = append(imports, fmt.Sprintf("%q", path))
	}
	testSource := fmt.Sprintf(`package fixture
import (
 "context"
 "testing"
 "github.com/ServalHQ/terraform-provider-serval/internal/customfield"
 "github.com/hashicorp/terraform-plugin-framework/%s/schema"
 %s
)
%s`, schemaKind, strings.Join(imports, "\n"), checks)
	for name, source := range map[string][]byte{"model.go": model, "schema.go": schema, "generated_test.go": []byte(testSource)} {
		if err := os.WriteFile(filepath.Join(directory, name), source, 0600); err != nil {
			t.Fatal(err)
		}
	}
	command := exec.Command("go", "test", "-mod=readonly", ".")
	command.Dir = directory
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("generated schema failed build/runtime integrity: %v\n%s\nmodel:\n%s\nschema:\n%s", err, output, model, schema)
	}
}

func TestRenderCompoundDefaultsAndIntegerRange(t *testing.T) {
	text := schemaTestType("string")
	object := &catalog.TerraformType{Kind: "object", Properties: []catalog.Property{{Name: "displayName", Type: text}}}
	list := &catalog.TerraformType{Kind: "array", Items: object}
	int32Type := schemaTestType("integer")
	int32Type.Schema.Format = "int32"
	attributes := []catalog.CompiledAttribute{
		{Name: "settings", Mode: "optional_computed", Type: object, Default: json.RawMessage(`{"displayName":"default"}`)},
		{Name: "items", Mode: "optional_computed", Type: list, Default: json.RawMessage(`[{"displayName":"first"}]`)},
		{Name: "members", Mode: "optional_computed", Type: list, Collection: "set", Default: json.RawMessage(`[]`)},
		{Name: "labels", Mode: "optional_computed", Type: &catalog.TerraformType{Kind: "object", AdditionalProperties: text}, Default: json.RawMessage(`{"foo":"bar"}`)},
		{Name: "ratio", Mode: "optional_computed", Type: schemaTestType("number"), Default: json.RawMessage(`0.12345678901234567890123456789`)},
		{Name: "limit", Mode: "optional", Type: int32Type},
	}
	model, source, err := RenderSchemas("fixture", false, attributes, nil)
	if err != nil {
		t.Fatal(err)
	}
	compileSchemaFixture(t, model, source, `
func TestGenerated(t *testing.T) {
 ctx:=context.Background()
 s:=Schema(ctx)
 if diags:=s.ValidateImplementation(ctx);diags.HasError(){t.Fatal(diags)}
 reflected,diags:=customfield.StructToAttributes[Model](ctx)
 if diags.HasError(){t.Fatal(diags)}
 for name,typ:=range reflected {if !typ.Equal(Attributes(ctx)[name]){t.Fatal(name)}}
 objectDefault:=defaults.ObjectResponse{}
 s.Attributes["settings"].(schema.SingleNestedAttribute).Default.DefaultObject(ctx,defaults.ObjectRequest{},&objectDefault)
 if objectDefault.Diagnostics.HasError() || objectDefault.PlanValue.IsNull(){t.Fatal(objectDefault)}
 if objectDefault.PlanValue.Attributes()["display_name"].(types.String).ValueString()!="default"{t.Fatal("object default lost name")}
 listDefault:=defaults.ListResponse{}
 s.Attributes["items"].(schema.ListNestedAttribute).Default.DefaultList(ctx,defaults.ListRequest{},&listDefault)
 if listDefault.Diagnostics.HasError() || len(listDefault.PlanValue.Elements())!=1{t.Fatal(listDefault)}
 setDefault:=defaults.SetResponse{}
 s.Attributes["members"].(schema.SetNestedAttribute).Default.DefaultSet(ctx,defaults.SetRequest{},&setDefault)
 if setDefault.Diagnostics.HasError() || setDefault.PlanValue.IsNull() || len(setDefault.PlanValue.Elements())!=0{t.Fatal(setDefault)}
 mapDefault:=defaults.MapResponse{}
 s.Attributes["labels"].(schema.MapAttribute).Default.DefaultMap(ctx,defaults.MapRequest{},&mapDefault)
 if mapDefault.Diagnostics.HasError() || len(mapDefault.PlanValue.Elements())!=1{t.Fatal(mapDefault)}
 numberDefault:=defaults.NumberResponse{}
 s.Attributes["ratio"].(schema.NumberAttribute).Default.DefaultNumber(ctx,defaults.NumberRequest{},&numberDefault)
 if numberDefault.Diagnostics.HasError() || numberDefault.PlanValue.ValueBigFloat().Text('f',29)!="0.12345678901234567890123456789"{t.Fatal(numberDefault)}
 for _,value:=range []int64{-2147483649,-2147483648,2147483647,2147483648} {
   response:=validator.Int64Response{}
   for _,check:=range s.Attributes["limit"].(schema.Int64Attribute).Validators {check.ValidateInt64(ctx,validator.Int64Request{ConfigValue:types.Int64Value(value)},&response)}
   if response.Diagnostics.HasError()!=(value < -2147483648 || value > 2147483647) {t.Fatalf("int32 bounds failed: %d %v",value,response.Diagnostics)}
 }
}
`, false, frameworkImport+"resource/schema/defaults", frameworkImport+"schema/validator", frameworkImport+"types")
}

func TestRenderExactlyOneUsesFrameworkValidation(t *testing.T) {
	text := schemaTestType("string")
	model, source, err := RenderSchemas("fixture", false, []catalog.CompiledAttribute{{Name: "left", Mode: "optional", Type: text}, {Name: "right", Mode: "optional", Type: text}}, []catalog.Constraint{{ExactlyOneOf: []string{"left", "right"}}})
	if err != nil {
		t.Fatal(err)
	}
	compileSchemaFixture(t, model, source, `
func TestGenerated(t *testing.T) {
 ctx:=context.Background()
 s:=Schema(ctx)
 if diags:=s.ValidateImplementation(ctx);diags.HasError(){t.Fatal(diags)}
 _,diags:=customfield.StructToAttributes[Model](ctx);if diags.HasError(){t.Fatal(diags)}
 var _ schema.Schema = s
 for _,count:=range []int{0,1,2} {
  values:=map[string]tftypes.Value{"left":tftypes.NewValue(tftypes.String,nil),"right":tftypes.NewValue(tftypes.String,nil)}
  if count>0 {values["left"]=tftypes.NewValue(tftypes.String,"x")}
  if count>1 {values["right"]=tftypes.NewValue(tftypes.String,"y")}
  config:=tfsdk.Config{Schema:s,Raw:tftypes.NewValue(s.Type().TerraformType(ctx),values)}
  response:=resource.ValidateConfigResponse{}
  for _,check:=range ConfigValidators(ctx){check.ValidateResource(ctx,resource.ValidateConfigRequest{Config:config},&response)}
  if response.Diagnostics.HasError()!=(count!=1){t.Fatalf("count %d: %v",count,response.Diagnostics)}
 }
}
`, false, frameworkImport+"resource", frameworkImport+"tfsdk", "github.com/hashicorp/terraform-plugin-go/tftypes")
}

func TestRenderSchemasRejectsUnsupportedBeforeOutput(t *testing.T) {
	text := schemaTestType("string")
	cycle := &catalog.TerraformType{Kind: "object"}
	cycle.Properties = []catalog.Property{{Name: "again", Type: cycle}}
	tests := []struct {
		name       string
		attributes []catalog.CompiledAttribute
		want       string
	}{
		{"dynamic", []catalog.CompiledAttribute{{Name: "provisioning", Mode: "required", Type: &catalog.TerraformType{Kind: "dynamic"}}}, "provisioning: dynamic"},
		{"recursive", []catalog.CompiledAttribute{{Name: "settings", Mode: "optional", Type: cycle}}, "settings.again: dynamic or recursive"},
		{"mixed-map", []catalog.CompiledAttribute{{Name: "settings", Mode: "optional", Type: &catalog.TerraformType{Kind: "object", Properties: []catalog.Property{{Name: "name", Type: text}}, AdditionalProperties: text}}}, "settings: mixed"},
		{"Go-collision", []catalog.CompiledAttribute{{Name: "foo_id", Mode: "optional", Type: text}, {Name: "fooID", Mode: "optional", Type: text}}, "collides"},
		{"invalid-default", []catalog.CompiledAttribute{{Name: "name", Mode: "optional", Type: text, Default: json.RawMessage(`"value"`)}}, "defaults require"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			model, schema, err := RenderSchemas("fixture", false, test.attributes, nil)
			if err == nil || !strings.Contains(err.Error(), test.want) || model != nil || schema != nil {
				t.Fatalf("want atomic failure containing %q, got %v, model=%d schema=%d", test.want, err, len(model), len(schema))
			}
		})
	}
}

func TestGeneratedNames(t *testing.T) {
	for input, want := range map[string]string{"workspace_id": "WorkspaceID", "targetId": "TargetID", "appResourceRoleIds": "AppResourceRoleIDs", "httpURL": "HTTPURL", "123_name": "Field123Name"} {
		if got := GoName(input); got != want {
			t.Errorf("GoName(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestRenderDataSourceRejectsFrameworkReservedName(t *testing.T) {
	attributes := []catalog.CompiledAttribute{{Name: "depends_on", Mode: "computed", Type: schemaTestType("string")}}
	model, schema, err := RenderSchemas("fixture", true, attributes, nil)
	if err == nil || !strings.Contains(err.Error(), "depends_on") || model != nil || schema != nil {
		t.Fatalf("expected atomic framework name validation failure, got %v", err)
	}
}

func TestRenderSingletonAllOfMetadata(t *testing.T) {
	wrap := func(schema *openapi3.Schema, kind string) *catalog.TerraformType {
		return &catalog.TerraformType{Kind: kind, Schema: &openapi3.Schema{AllOf: openapi3.SchemaRefs{{Value: schema}}}}
	}
	server := openapi3.NewStringSchema()
	server.ReadOnly = true
	nullable := openapi3.NewStringSchema()
	nullable.Nullable = true
	limit := openapi3.NewIntegerSchema()
	limit.Format = "int32"
	limit.Description = "Original description."
	limitType := wrap(limit, "integer")
	limitType.Schema.Description = "Public limit."
	shared := &catalog.TerraformType{Kind: "object", Schema: openapi3.NewObjectSchema(), Properties: []catalog.Property{
		{Name: "serverId", Required: true, Type: wrap(server, "string")},
		{Name: "nullable", Required: true, Type: wrap(nullable, "string")},
		{Name: "limit", Required: true, Type: limitType},
	}}
	before, err := json.Marshal(shared)
	if err != nil {
		t.Fatal(err)
	}
	attributes := []catalog.CompiledAttribute{{Name: "settings", Mode: "required", Type: shared}}
	operation := catalog.CompiledOperation{Role: "create", Inputs: []catalog.CompiledInput{{Attribute: "settings", Type: shared}}}
	model, schema, err := RenderSchemas("fixture", false, attributes, nil, operation)
	if err != nil {
		t.Fatal(err)
	}
	projection, err := renderProjection(shared)
	if err != nil {
		t.Fatal(err)
	}
	compileSchemaFixture(t, model, schema, `
func TestAllOf(t *testing.T) {
 ctx:=context.Background()
 s:=Schema(ctx)
 if diags:=s.ValidateImplementation(ctx);diags.HasError(){t.Fatal(diags)}
 settings:=s.Attributes["settings"].(schema.SingleNestedAttribute)
 if !settings.Attributes["server_id"].IsComputed() || settings.Attributes["server_id"].IsRequired(){t.Fatal("readOnly annotation was lost")}
 limit:=settings.Attributes["limit"].(schema.Int64Attribute)
 if limit.MarkdownDescription!="Public limit."{t.Fatal("wrapper description was lost")}
 response:=validator.Int64Response{}
 for _,check:=range limit.Validators{check.ValidateInt64(ctx,validator.Int64Request{ConfigValue:types.Int64Value(2147483648)},&response)}
 if !response.Diagnostics.HasError(){t.Fatal("allOf int32 bound was lost")}
 value:=customfield.NewObjectMust(ctx,&ModelSettings{ServerID:types.StringUnknown(),Limit:types.Int64Value(1),Nullable:types.StringNull()})
 projection:=`+projection+`
 raw,present,err:=apijson.EncodeInput(ctx,value,true,apijson.Presence{Omitted:"error",Null:"reject",Empty:"send"},projection)
 if err!=nil || !present || string(raw)!="{\"limit\":1,\"nullable\":null}"{t.Fatalf("allOf write projection=%s,%v,%v",raw,present,err)}
}
`, false, frameworkImport+"types", frameworkImport+"schema/validator", "github.com/ServalHQ/terraform-provider-serval/internal/apijson")
	after, err := json.Marshal(shared)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("generation mutated original schemas: %v", err)
	}
}
