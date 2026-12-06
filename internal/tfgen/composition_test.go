package tfgen

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestGeneratedTaggedUnionUsesTypedFieldsAndFrameworkValidation(t *testing.T) {
	linked := openapi3.NewObjectSchema().WithProperty("linkedRoleIds", openapi3.NewArraySchema().WithItems(openapi3.NewStringSchema()))
	linked.Required = []string{"linkedRoleIds"}
	branch := func(name string, value *openapi3.Schema) *openapi3.SchemaRef {
		return &openapi3.SchemaRef{Value: openapi3.NewObjectSchema().WithProperty(name, value).WithRequired([]string{name})}
	}
	union := openapi3.NewObjectSchema()
	union.OneOf = openapi3.SchemaRefs{branch("linkedRoles", linked), branch("manual", openapi3.NewObjectSchema())}
	composed := openapi3.NewObjectSchema()
	composed.AllOf = openapi3.SchemaRefs{{Value: openapi3.NewObjectSchema().WithProperty("notify", openapi3.NewBoolSchema())}, {Value: union}}
	value := &catalog.TerraformType{Kind: "dynamic", Schema: composed}
	before, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	model, schema, err := RenderSchemas("fixture", false, []catalog.CompiledAttribute{{Name: "provisioning_method", Mode: "optional", Type: value}}, nil,
		catalog.CompiledOperation{Role: "create", Inputs: []catalog.CompiledInput{{Attribute: "provisioning_method", Type: value}}})
	if err != nil {
		t.Fatal(err)
	}
	projection, err := renderProjection(value)
	if err != nil {
		t.Fatal(err)
	}
	after, err := json.Marshal(value)
	if err != nil || string(before) != string(after) {
		t.Fatal("rendering changed the original API schema")
	}
	compileSchemaFixture(t, model, schema, `
func TestVariants(t *testing.T) {
 ctx:=context.Background()
 s:=Schema(ctx)
 if diags:=s.ValidateImplementation(ctx);diags.HasError(){t.Fatal(diags)}
 if _,diags:=customfield.StructToAttributes[Model](ctx);diags.HasError(){t.Fatal(diags)}
 method:=s.Attributes["provisioning_method"].(schema.SingleNestedAttribute)
 linked:=method.Attributes["linked_roles"].(schema.SingleNestedAttribute)
 manual:=method.Attributes["manual"].(schema.SingleNestedAttribute)
 if !linked.IsOptional() || !manual.IsOptional() || !linked.Attributes["linked_role_ids"].IsRequired(){t.Fatal("branch field modes do not preserve the API requirements")}
 for _,test:=range []struct{raw string; invalid bool}{
  {"null",false},
  {"{}",true},
  {"{\"linkedRoles\":{\"linkedRoleIds\":[\"role-1\",\"role-2\"]}}",false},
  {"{\"manual\":{}}",false},
  {"{\"manual\":{},\"linkedRoles\":{\"linkedRoleIds\":[]}}",true},
 } {
  var model Model
  if err:=apijson.DecodeValue(json.RawMessage(test.raw),&model.ProvisioningMethod);err!=nil {t.Fatal(err)}
  state:=tfsdk.State{Schema:s}
  if d:=state.Set(ctx,model);d.HasError(){t.Fatal(d)}
  config:=tfsdk.Config{Schema:s,Raw:state.Raw}
  if test.raw=="null" {continue}
  var rawValue customfield.NestedObject[ModelProvisioningMethodLinkedRoles]
  if d:=config.GetAttribute(ctx,path.Root("provisioning_method").AtName("linked_roles"),&rawValue);d.HasError(){t.Fatal(d)}
  v,diags:=rawValue.ToObjectValue(ctx)
  if diags.HasError(){t.Fatal(diags)}
  response:=validator.ObjectResponse{}
  for _,check:=range linked.Validators {
   check.ValidateObject(ctx,validator.ObjectRequest{Config:config,Path:path.Root("provisioning_method").AtName("linked_roles"),PathExpression:path.MatchRoot("provisioning_method").AtName("linked_roles"),ConfigValue:v},&response)
  }
  if response.Diagnostics.HasError()!=test.invalid {t.Fatalf("%s: %v",test.raw,response.Diagnostics)}
  if !test.invalid {
   raw,present,err:=apijson.EncodeInput(ctx,model.ProvisioningMethod,true,apijson.Presence{Omitted:"omit",Null:"reject",Empty:"send"},`+projection+`)
   if err!=nil || !present || string(raw)!=test.raw {t.Fatalf("roundtrip %s => %s, %v",test.raw,raw,err)}
  }
 }
 var changed Model
 if err:=apijson.DecodeValue(json.RawMessage(`+"`"+`{"linkedRoles":{"linkedRoleIds":["before"]}}`+"`"+`),&changed.ProvisioningMethod);err!=nil{t.Fatal(err)}
 if err:=apijson.DecodeValue(json.RawMessage(`+"`"+`{"manual":{}}`+"`"+`),&changed.ProvisioningMethod);err!=nil{t.Fatal(err)}
 raw,_,err:=apijson.EncodeInput(ctx,changed.ProvisioningMethod,true,apijson.Presence{Omitted:"omit",Null:"reject",Empty:"send"},`+projection+`)
 if err!=nil || string(raw)!=`+"`"+`{"manual":{}}`+"`"+` {t.Fatalf("old variant survived readback: %s, %v",raw,err)}
}
`, false, "encoding/json", "github.com/ServalHQ/terraform-provider-serval/internal/apijson", frameworkImport+"tfsdk", frameworkImport+"path", frameworkImport+"schema/validator")
}

func TestVariantProjectionRejectsAmbiguousBranches(t *testing.T) {
	for _, schema := range []*openapi3.Schema{
		{OneOf: openapi3.SchemaRefs{{Value: openapi3.NewStringSchema()}, {Value: openapi3.NewIntegerSchema()}}},
		{OneOf: openapi3.SchemaRefs{{Value: openapi3.NewObjectSchema().WithProperty("target", openapi3.NewStringSchema()).WithRequired([]string{"target"})}, {Value: openapi3.NewObjectSchema().WithProperty("target", openapi3.NewBoolSchema()).WithRequired([]string{"target"})}}},
	} {
		if _, err := staticProjection(&catalog.TerraformType{Kind: "dynamic", Schema: schema}); err == nil {
			t.Fatal("ambiguous composition was silently flattened")
		}
	}
}

func TestVariantProjectionRejectsAdditionalPropertiesInBranches(t *testing.T) {
	for _, typed := range []bool{false, true} {
		branch := openapi3.NewObjectSchema().WithProperty("target", openapi3.NewStringSchema()).WithRequired([]string{"target"})
		if typed {
			branch.AdditionalProperties.Schema = &openapi3.SchemaRef{Value: openapi3.NewStringSchema()}
		} else {
			allowed := true
			branch.AdditionalProperties.Has = &allowed
		}
		union := openapi3.NewObjectSchema()
		union.OneOf = openapi3.SchemaRefs{
			{Value: branch},
			{Value: openapi3.NewObjectSchema().WithProperty("manual", openapi3.NewObjectSchema()).WithRequired([]string{"manual"})},
		}
		if _, err := staticProjection(&catalog.TerraformType{Kind: "dynamic", Schema: union}); err == nil || !strings.Contains(err.Error(), "composed additional properties") {
			t.Fatalf("branch additional properties cannot be projected losslessly (typed=%v): %v", typed, err)
		}
	}
}

func TestVariantMemberOverridesRejected(t *testing.T) {
	branch := func(name string) *openapi3.SchemaRef {
		return &openapi3.SchemaRef{Value: openapi3.NewObjectSchema().WithProperty(name, openapi3.NewObjectSchema()).WithRequired([]string{name})}
	}
	union := openapi3.NewObjectSchema()
	union.OneOf = openapi3.SchemaRefs{branch("automatic"), branch("manual")}
	value := &catalog.TerraformType{Kind: "dynamic", Schema: union}
	for _, member := range []string{"automatic", "manual"} {
		for _, override := range []catalog.CompiledFieldOverride{
			{Mode: "optional_computed", Default: json.RawMessage(`{}`)},
			{Mode: "optional_computed", RequireConfiguration: true},
			{Mode: "required"},
			{Mode: "computed"},
			{Mode: "optional"},
		} {
			_, _, err := RenderSchemas("fixture", false, []catalog.CompiledAttribute{{Name: "method", Mode: "required", Type: value, Fields: map[string]catalog.CompiledFieldOverride{member: override}}}, nil,
				catalog.CompiledOperation{Role: "create", Inputs: []catalog.CompiledInput{{Attribute: "method", Type: value}}})
			if err == nil || !strings.Contains(err.Error(), "oneOf variant members cannot override mode or default") {
				t.Fatalf("alternative %s with override %+v should fail explicitly, got %v", member, override, err)
			}
		}
	}
}

func TestComputedReplacementOnlyWhenConfigured(t *testing.T) {
	model, source, err := RenderSchemas("fixture", false, []catalog.CompiledAttribute{{Name: "identifier", Mode: "optional_computed", RequiresReplace: true, Type: schemaTestType("string")}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	compileSchemaFixture(t, model, source, `
func TestReplacement(t *testing.T) {
 ctx:=context.Background()
 s:=Schema(ctx)
 if _,d:=customfield.StructToAttributes[Model](ctx);d.HasError(){t.Fatal(d)}
 previous:=Model{Identifier:types.StringValue("assigned")}
 state:=tfsdk.State{Schema:s}
 if d:=state.Set(ctx,previous);d.HasError(){t.Fatal(d)}
 for _,test:=range []struct{configured types.String; plan types.String; replace bool}{
  {types.StringNull(),types.StringUnknown(),false},
  {types.StringValue("changed"),types.StringValue("changed"),true},
  {types.StringValue("assigned"),types.StringValue("assigned"),false},
 } {
  plan:=tfsdk.Plan{Schema:s}
  if d:=plan.Set(ctx,Model{Identifier:test.plan});d.HasError(){t.Fatal(d)}
  result:=planmodifier.StringResponse{PlanValue:test.plan}
  request:=planmodifier.StringRequest{ConfigValue:test.configured,PlanValue:test.plan,StateValue:previous.Identifier,Plan:plan,State:state}
  for _,modifier:=range s.Attributes["identifier"].(schema.StringAttribute).PlanModifiers{modifier.PlanModifyString(ctx,request,&result)}
  if result.Diagnostics.HasError() || result.RequiresReplace!=test.replace{t.Fatalf("configured=%v plan=%v: %+v",test.configured,test.plan,result)}
 }
}
`, false, frameworkImport+"types", frameworkImport+"tfsdk", frameworkImport+"resource/schema/planmodifier")
}
