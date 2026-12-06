package tfgen

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
)

func TestGeneratedExplicitNestedConfigurationThroughProtocol(t *testing.T) {
	text, boolean := schemaTestType("string"), schemaTestType("boolean")
	ids := &catalog.TerraformType{Kind: "array", Items: text}
	object := &catalog.TerraformType{Kind: "object", Properties: []catalog.Property{
		{Name: "apiIds", Required: true, Type: ids}, {Name: "enabled", Type: boolean},
	}}
	fields := map[string]catalog.CompiledFieldOverride{
		"apiIds":  {Name: "member_ids", Collection: "set", Mode: "optional_computed", RequireConfiguration: true},
		"enabled": {Mode: "optional_computed", RequireConfiguration: true},
	}
	model, source, err := RenderSchemas("fixture", false, []catalog.CompiledAttribute{
		{Name: "id", Mode: "computed", Type: text},
		{Name: "name", Mode: "required", Type: text},
		{Name: "settings", Mode: "optional_computed", Type: object, Fields: fields},
		{Name: "rows", Mode: "optional_computed", Type: &catalog.TerraformType{Kind: "array", Items: object}, Fields: fields},
		{Name: "members", Mode: "optional_computed", Collection: "set", Type: &catalog.TerraformType{Kind: "array", Items: object}, Fields: fields},
		{Name: "mapping", Mode: "optional_computed", Type: &catalog.TerraformType{Kind: "object", AdditionalProperties: object}, Fields: fields},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	compileSchemaFixture(t, model, source, schemaProtocolFixture+`
func TestExplicitChildren(t *testing.T){
 ctx:=context.Background();s:=Schema(ctx)
 if diags:=s.ValidateImplementation(ctx);diags.HasError(){t.Fatal(diags)}
 if _,diags:=customfield.StructToAttributes[Model](ctx);diags.HasError(){t.Fatal(diags)}
 settings:=s.Attributes["settings"].(schema.SingleNestedAttribute)
 ids:=settings.Attributes["member_ids"].(schema.SetAttribute)
 if !ids.IsOptional() || !ids.IsComputed() || ids.Default!=nil || len(settings.Validators)!=1{t.Fatal("explicit-field schema must retain Optional+Computed without defaults and validate its parent")}
 if len(s.Attributes["rows"].(schema.ListNestedAttribute).NestedObject.Validators)!=1 || len(s.Attributes["members"].(schema.SetNestedAttribute).NestedObject.Validators)!=1 || len(s.Attributes["mapping"].(schema.MapNestedAttribute).NestedObject.Validators)!=1{t.Fatal("collection element validators missing")}
 server:=providerserver.NewProtocol6(fixtureProvider{})()
 response,err:=server.GetProviderSchema(ctx,&tfprotov6.GetProviderSchemaRequest{})
 if err!=nil{t.Fatal(err)}
 assertProtocolDiagnostics(t,response.Diagnostics,false)
 valueType:=response.ResourceSchemas["fixture_object"].ValueType()
 dynamic:=func(raw string)*tfprotov6.DynamicValue{
  value,err:=tftypes.ValueFromJSON([]byte(raw),valueType);if err!=nil{t.Fatal(err)}
  result,err:=tfprotov6.NewDynamicValue(valueType,value);if err!=nil{t.Fatal(err)};return &result
 }
 for _,test:=range []struct{name,raw string;invalid bool}{
  {"omitted parent","{\"name\":\"same\"}",false},
  {"empty object","{\"name\":\"same\",\"settings\":{}}",true},
  {"missing child","{\"name\":\"same\",\"settings\":{\"member_ids\":[]}}",true},
  {"explicit null child","{\"name\":\"same\",\"settings\":{\"member_ids\":null,\"enabled\":false}}",true},
  {"explicit empty and false","{\"name\":\"same\",\"settings\":{\"member_ids\":[],\"enabled\":false}}",false},
  {"invalid list element","{\"name\":\"same\",\"rows\":[{\"member_ids\":[\"a\"],\"enabled\":true},{}]}",true},
  {"invalid set element","{\"name\":\"same\",\"members\":[{}]}",true},
  {"invalid map element","{\"name\":\"same\",\"mapping\":{\"one\":{}}}",true},
  {"valid collections","{\"name\":\"same\",\"rows\":[{\"member_ids\":[\"a\"],\"enabled\":false}],\"members\":[{\"member_ids\":[],\"enabled\":true}],\"mapping\":{\"one\":{\"member_ids\":[],\"enabled\":false}}}",false},
 }{
  t.Run(test.name,func(t *testing.T){
   result,err:=server.ValidateResourceConfig(ctx,&tfprotov6.ValidateResourceConfigRequest{TypeName:"fixture_object",Config:dynamic(test.raw)})
   if err!=nil{t.Fatal(err)};assertProtocolDiagnostics(t,result.Diagnostics,test.invalid)
  })
 }
 for _,wholeParent:=range []bool{false,true}{
  raw:=dynamic("{\"name\":\"same\",\"settings\":{\"member_ids\":[],\"enabled\":false}}")
  value,err:=raw.Unmarshal(valueType);if err!=nil{t.Fatal(err)}
  var values map[string]tftypes.Value;if err:=value.As(&values);err!=nil{t.Fatal(err)}
  if wholeParent{values["settings"]=tftypes.NewValue(values["settings"].Type(),tftypes.UnknownValue)}else{
   var children map[string]tftypes.Value;if err:=values["settings"].As(&children);err!=nil{t.Fatal(err)}
   children["member_ids"]=tftypes.NewValue(children["member_ids"].Type(),tftypes.UnknownValue)
   values["settings"]=tftypes.NewValue(values["settings"].Type(),children)
  }
  config,err:=tfprotov6.NewDynamicValue(valueType,tftypes.NewValue(valueType,values));if err!=nil{t.Fatal(err)}
  result,err:=server.ValidateResourceConfig(ctx,&tfprotov6.ValidateResourceConfigRequest{TypeName:"fixture_object",Config:&config})
  if err!=nil{t.Fatal(err)};assertProtocolDiagnostics(t,result.Diagnostics,false)
 }
 prior:=dynamic("{\"id\":\"retained\",\"name\":\"same\",\"settings\":{\"member_ids\":[\"existing\"],\"enabled\":true}}")
 for _,config:=range []*tfprotov6.DynamicValue{
  dynamic("{\"name\":\"same\"}"),
  dynamic("{\"name\":\"same\",\"settings\":{\"member_ids\":[\"existing\"],\"enabled\":true}}"),
 }{
  plan,err:=server.PlanResourceChange(ctx,&tfprotov6.PlanResourceChangeRequest{TypeName:"fixture_object",PriorState:prior,ProposedNewState:prior,Config:config})
  if err!=nil{t.Fatal(err)};assertProtocolDiagnostics(t,plan.Diagnostics,false)
  old,err:=prior.Unmarshal(valueType);if err!=nil{t.Fatal(err)}
  planned,err:=plan.PlannedState.Unmarshal(valueType);if err!=nil{t.Fatal(err)}
  if !planned.Equal(old){t.Fatalf("explicit configuration metadata changed a stable plan: %s",planned)}
 }
}
`, false, "github.com/ServalHQ/terraform-provider-serval/internal/tfruntime", frameworkImport+"provider", frameworkImport+"providerserver", frameworkImport+"resource", frameworkImport+"datasource", "github.com/hashicorp/terraform-plugin-go/tfprotov6", "github.com/hashicorp/terraform-plugin-go/tftypes")
}

func TestRequireConfigurationRejectsUnsupportedSchemas(t *testing.T) {
	value := &catalog.TerraformType{Kind: "object", Properties: []catalog.Property{{Name: "child", Type: schemaTestType("string")}}}
	for _, test := range []struct {
		mode       string
		dataSource bool
		field      catalog.CompiledFieldOverride
	}{
		{"optional", false, catalog.CompiledFieldOverride{Mode: "required", RequireConfiguration: true}},
		{"optional", false, catalog.CompiledFieldOverride{Mode: "optional_computed", RequireConfiguration: true, Default: json.RawMessage(`"x"`)}},
		{"computed", false, catalog.CompiledFieldOverride{Mode: "optional_computed", RequireConfiguration: true}},
		{"optional", true, catalog.CompiledFieldOverride{Mode: "optional_computed", RequireConfiguration: true}},
	} {
		_, _, err := RenderSchemas("fixture", test.dataSource, []catalog.CompiledAttribute{{Name: "settings", Mode: test.mode, Type: value, Fields: map[string]catalog.CompiledFieldOverride{"child": test.field}}}, nil)
		if err == nil || !strings.Contains(err.Error(), "require_configuration") && !strings.Contains(err.Error(), "read-only") {
			t.Fatalf("unsupported explicit-field setting accepted: %v", err)
		}
	}
}
