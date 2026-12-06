package tfgen

import (
	"encoding/json"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestGeneratedNestedSetsAndDefaults(t *testing.T) {
	ids := openapi3.NewArraySchema().WithItems(openapi3.NewStringSchema())
	groups := openapi3.NewObjectSchema().WithProperty("ids", ids)
	linked := openapi3.NewObjectSchema().WithProperty("linkedRoleIds", ids).WithProperty("linkedGroups", groups)
	union := openapi3.NewObjectSchema()
	union.OneOf = openapi3.SchemaRefs{
		{Value: openapi3.NewObjectSchema().WithProperty("linked", linked).WithRequired([]string{"linked"})},
		{Value: openapi3.NewObjectSchema().WithProperty("manual", openapi3.NewObjectSchema()).WithRequired([]string{"manual"})},
	}
	value := &catalog.TerraformType{Kind: "dynamic", Schema: union}
	fields := map[string]catalog.CompiledFieldOverride{"linked": {Fields: map[string]catalog.CompiledFieldOverride{
		"linkedRoleIds": {Collection: "set", Mode: "optional_computed", Default: json.RawMessage(`[]`)},
		"linkedGroups": {Mode: "optional_computed", Default: json.RawMessage(`{"ids":[]}`), Fields: map[string]catalog.CompiledFieldOverride{
			"ids": {Collection: "set", Mode: "optional_computed", Default: json.RawMessage(`[]`)},
		}},
	}}}
	model, schema, err := RenderSchemas("fixture", false, []catalog.CompiledAttribute{{Name: "method", Mode: "optional", Type: value, Fields: fields}}, nil,
		catalog.CompiledOperation{Role: "create", Inputs: []catalog.CompiledInput{{Attribute: "method", Type: value}}})
	if err != nil {
		t.Fatal(err)
	}
	projection, err := renderProjection(value)
	if err != nil {
		t.Fatal(err)
	}
	compileSchemaFixture(t, model, schema, `
func TestNestedCollections(t *testing.T) {
 ctx:=context.Background()
 s:=Schema(ctx)
 if diags:=s.ValidateImplementation(ctx);diags.HasError(){t.Fatal(diags)}
 if _,diags:=customfield.StructToAttributes[Model](ctx);diags.HasError(){t.Fatal(diags)}
 linked:=s.Attributes["method"].(schema.SingleNestedAttribute).Attributes["linked"].(schema.SingleNestedAttribute)
 ids:=linked.Attributes["linked_role_ids"].(schema.SetAttribute)
 if !ids.IsOptional() || !ids.IsComputed(){t.Fatal("nested mode override lost")}
 setDefault:=defaults.SetResponse{}
 ids.Default.DefaultSet(ctx,defaults.SetRequest{},&setDefault)
 if setDefault.Diagnostics.HasError() || setDefault.PlanValue.IsNull() || len(setDefault.PlanValue.Elements())!=0{t.Fatal(setDefault)}
 groupDefault:=defaults.ObjectResponse{}
 linked.Attributes["linked_groups"].(schema.SingleNestedAttribute).Default.DefaultObject(ctx,defaults.ObjectRequest{},&groupDefault)
 if groupDefault.Diagnostics.HasError() || groupDefault.PlanValue.IsNull(){t.Fatal(groupDefault)}
 nestedSet,diags:=groupDefault.PlanValue.Attributes()["ids"].(customfield.Set[types.String]).ToSetValue(ctx)
 if diags.HasError() || nestedSet.IsNull() || len(nestedSet.Elements())!=0{t.Fatal("nested object default lost set shape",diags)}
 var before,after Model
 if err:=apijson.DecodeValue(json.RawMessage(`+"`"+`{"linked":{"linkedRoleIds":["a","b"],"linkedGroups":{"ids":["g1","g2"]}}}`+"`"+`),&before.Method);err!=nil{t.Fatal(err)}
 if err:=apijson.DecodeValue(json.RawMessage(`+"`"+`{"linked":{"linkedRoleIds":["b","a"],"linkedGroups":{"ids":["g2","g1"]}}}`+"`"+`),&after.Method);err!=nil{t.Fatal(err)}
 if !before.Method.Equal(after.Method){t.Fatal("server collection ordering changed Terraform state")}
 raw,included,err:=apijson.EncodeInput(ctx,before.Method,true,apijson.Presence{Omitted:"omit",Null:"reject",Empty:"send"},`+projection+`)
 if err!=nil || !included{t.Fatal(err)}
 var result map[string]map[string]json.RawMessage
 if err:=json.Unmarshal(raw,&result);err!=nil{t.Fatal(err)}
 if string(result["linked"]["linkedRoleIds"])!="[\"a\",\"b\"]"{t.Fatalf("set did not encode as API array: %s",raw)}
}
`, false, "encoding/json", "github.com/ServalHQ/terraform-provider-serval/internal/apijson", frameworkImport+"types", frameworkImport+"resource/schema/defaults")
}

func TestNestedModesCannotInventWritableFields(t *testing.T) {
	text := schemaTestType("string")
	value := &catalog.TerraformType{Kind: "object", Properties: []catalog.Property{{Name: "name", Required: true, Type: text}}}
	for _, test := range []struct{ rootMode, mode, defaultJSON string }{{"computed", "optional", ""}, {"optional", "optional", ""}, {"optional", "computed", ""}, {"optional", "optional_computed", ""}, {"optional", "optional_computed", "null"}} {
		_, _, err := RenderSchemas("fixture", false, []catalog.CompiledAttribute{{Name: "object", Mode: test.rootMode, Type: value, Fields: map[string]catalog.CompiledFieldOverride{"name": {Mode: test.mode, Default: json.RawMessage(test.defaultJSON)}}}}, nil)
		if err == nil {
			t.Fatal("nested override bypassed read-only or required input semantics")
		}
	}
}
