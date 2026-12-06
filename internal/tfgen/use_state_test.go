package tfgen

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
)

func TestGeneratedUseStateForUnknownThroughProtocol(t *testing.T) {
	text := schemaTestType("string")
	attributes := []catalog.CompiledAttribute{
		{Name: "id", Mode: "computed", Type: text},
		{Name: "name", Mode: "required", Type: text},
		{Name: "immutable", Mode: "optional_computed", Type: text, UseStateForUnknown: true, RequiresReplace: true},
		{Name: "stable_string", Mode: "computed", Type: text, UseStateForUnknown: true},
		{Name: "stable_boolean", Mode: "optional_computed", Type: schemaTestType("boolean"), UseStateForUnknown: true},
		{Name: "stable_integer", Mode: "computed", Type: schemaTestType("integer"), UseStateForUnknown: true},
		{Name: "stable_number", Mode: "computed", Type: schemaTestType("number"), UseStateForUnknown: true},
		{Name: "stable_object", Mode: "optional_computed", Type: &catalog.TerraformType{Kind: "object", Properties: []catalog.Property{{Name: "child", Type: text}}}, UseStateForUnknown: true},
		{Name: "stable_list", Mode: "computed", Type: &catalog.TerraformType{Kind: "array", Items: text}, UseStateForUnknown: true},
		{Name: "stable_set", Mode: "computed", Type: &catalog.TerraformType{Kind: "array", Items: text}, Collection: "set", UseStateForUnknown: true},
		{Name: "stable_map", Mode: "computed", Type: &catalog.TerraformType{Kind: "object", AdditionalProperties: text}, UseStateForUnknown: true},
	}
	model, source, err := RenderSchemas("fixture", false, attributes, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, category := range []string{"string", "bool", "int64", "number", "object", "list", "set", "map"} {
		if !strings.Contains(string(source), category+"planmodifier.UseStateForUnknown()") {
			t.Fatalf("missing standard %s modifier", category)
		}
	}
	compileSchemaFixture(t, model, source, schemaProtocolFixture+`
func TestStableStatePlans(t *testing.T){
 ctx:=context.Background();s:=Schema(ctx)
 if diags:=s.ValidateImplementation(ctx);diags.HasError(){t.Fatal(diags)}
 if _,diags:=customfield.StructToAttributes[Model](ctx);diags.HasError(){t.Fatal(diags)}
 if len(s.Attributes["immutable"].(schema.StringAttribute).PlanModifiers)!=2{t.Fatal("replacement and stable-state modifiers must coexist")}
 server:=providerserver.NewProtocol6(fixtureProvider{})()
 schemas,err:=server.GetProviderSchema(ctx,&tfprotov6.GetProviderSchemaRequest{});if err!=nil{t.Fatal(err)}
 assertProtocolDiagnostics(t,schemas.Diagnostics,false)
 valueType:=schemas.ResourceSchemas["fixture_object"].ValueType()
 dynamic:=func(value tftypes.Value)*tfprotov6.DynamicValue{
  result,err:=tfprotov6.NewDynamicValue(valueType,value);if err!=nil{t.Fatal(err)};return &result
 }
 parse:=func(raw string)tftypes.Value{value,err:=tftypes.ValueFromJSON([]byte(raw),valueType);if err!=nil{t.Fatal(err)};return value}
 for _,test:=range []struct{name,raw string}{
  {"known values","{\"id\":\"kept\",\"name\":\"before\",\"immutable\":\"assigned\",\"stable_string\":\"kept\",\"stable_boolean\":false,\"stable_integer\":42,\"stable_number\":1.25,\"stable_object\":{\"child\":\"kept\"},\"stable_list\":[\"a\"],\"stable_set\":[\"b\",\"a\"],\"stable_map\":{\"key\":\"kept\"}}"},
  {"known nulls","{\"id\":\"kept\",\"name\":\"before\"}"},
 }{t.Run(test.name,func(t *testing.T){
  prior:=parse(test.raw);var expected map[string]tftypes.Value;if err:=prior.As(&expected);err!=nil{t.Fatal(err)}
  expected=maps.Clone(expected)
  expected["name"]=tftypes.NewValue(tftypes.String,"after")
  proposed:=tftypes.NewValue(valueType,expected)
  plan,err:=server.PlanResourceChange(ctx,&tfprotov6.PlanResourceChangeRequest{TypeName:"fixture_object",PriorState:dynamic(prior),ProposedNewState:dynamic(proposed),Config:dynamic(parse("{\"name\":\"after\"}"))})
  if err!=nil{t.Fatal(err)};assertProtocolDiagnostics(t,plan.Diagnostics,false)
  actual,err:=plan.PlannedState.Unmarshal(valueType);if err!=nil{t.Fatal(err)}
  if !actual.Equal(proposed){t.Fatalf("stable siblings changed when only name changed: got %s, want %s",actual,proposed)}
  if len(plan.RequiresReplace)!=0{t.Fatal("unconfigured stable identity forced replacement")}
 })}
 prior:=parse("{\"id\":\"kept\",\"name\":\"before\",\"immutable\":\"old\"}")
 config:=parse("{\"name\":\"after\",\"immutable\":\"new\"}")
 proposed:=parse("{\"id\":\"kept\",\"name\":\"after\",\"immutable\":\"new\"}")
 plan,err:=server.PlanResourceChange(ctx,&tfprotov6.PlanResourceChangeRequest{TypeName:"fixture_object",PriorState:dynamic(prior),ProposedNewState:dynamic(proposed),Config:dynamic(config)})
 if err!=nil{t.Fatal(err)};assertProtocolDiagnostics(t,plan.Diagnostics,false)
 if len(plan.RequiresReplace)!=1 || !plan.RequiresReplace[0].Equal(tftypes.NewAttributePath().WithAttributeName("immutable")){t.Fatal("configured replacement rule lost",plan.RequiresReplace)}
 var unknown map[string]tftypes.Value;if err:=config.As(&unknown);err!=nil{t.Fatal(err)}
 unknown["stable_boolean"]=tftypes.NewValue(tftypes.Bool,tftypes.UnknownValue)
 unknownConfig:=tftypes.NewValue(valueType,unknown)
 plan,err=server.PlanResourceChange(ctx,&tfprotov6.PlanResourceChangeRequest{TypeName:"fixture_object",PriorState:dynamic(prior),ProposedNewState:dynamic(unknownConfig),Config:dynamic(unknownConfig)})
 if err!=nil{t.Fatal(err)};assertProtocolDiagnostics(t,plan.Diagnostics,false)
 result,err:=plan.PlannedState.Unmarshal(valueType);if err!=nil{t.Fatal(err)}
 var values map[string]tftypes.Value;if err:=result.As(&values);err!=nil{t.Fatal(err)}
 if values["stable_boolean"].IsKnown(){t.Fatal("unknown configured value was replaced with old state")}
 create:=parse("{\"name\":\"new\"}")
 plan,err=server.PlanResourceChange(ctx,&tfprotov6.PlanResourceChangeRequest{TypeName:"fixture_object",PriorState:dynamic(tftypes.NewValue(valueType,nil)),ProposedNewState:dynamic(create),Config:dynamic(create)})
 if err!=nil{t.Fatal(err)};assertProtocolDiagnostics(t,plan.Diagnostics,false)
 result,err=plan.PlannedState.Unmarshal(valueType);if err!=nil{t.Fatal(err)}
 if err:=result.As(&values);err!=nil{t.Fatal(err)}
 if values["stable_string"].IsKnown(){t.Fatal("new resource copied a null value from nonexistent state")}
}
`, false, "maps", "github.com/ServalHQ/terraform-provider-serval/internal/tfruntime", frameworkImport+"provider", frameworkImport+"providerserver", frameworkImport+"resource", frameworkImport+"datasource", "github.com/hashicorp/terraform-plugin-go/tfprotov6", "github.com/hashicorp/terraform-plugin-go/tftypes")
}

func TestUseStateForUnknownRejectsInvalidCompiledSettings(t *testing.T) {
	for _, test := range []struct {
		mode       string
		dataSource bool
		fallback   json.RawMessage
	}{
		{"required", false, nil}, {"optional", false, nil}, {"computed", true, nil}, {"optional_computed", false, json.RawMessage(`"default"`)},
	} {
		_, _, err := RenderSchemas("fixture", test.dataSource, []catalog.CompiledAttribute{{Name: "value", Mode: test.mode, Default: test.fallback, UseStateForUnknown: true, Type: schemaTestType("string")}}, nil)
		if err == nil || !strings.Contains(err.Error(), "use_state_for_unknown requires") {
			t.Fatalf("invalid stable-state setting accepted: %v", err)
		}
	}
}
