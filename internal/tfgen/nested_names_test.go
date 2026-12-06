package tfgen

import (
	"encoding/json"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestNestedRenamesPreserveDefaultsAndGoFields(t *testing.T) {
	shape, err := catalog.ObjectProjection(openapi3.NewObjectSchema().WithProperty("apiName", openapi3.NewStringSchema()))
	if err != nil {
		t.Fatal(err)
	}
	model, schema, err := RenderSchemas("fixture", false, []catalog.CompiledAttribute{{Name: "settings", Mode: "optional_computed", Default: json.RawMessage(`{"apiName":"default value"}`), Type: shape, Fields: map[string]catalog.CompiledFieldOverride{"apiName": {Name: "display_name"}}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	compileSchemaFixture(t, model, schema, `
func TestDefaultName(t *testing.T){
 ctx:=context.Background()
 if _,diags:=customfield.StructToAttributes[Model](ctx);diags.HasError(){t.Fatal(diags)}
 attr:=Schema(ctx).Attributes["settings"].(schema.SingleNestedAttribute)
 response:=defaults.ObjectResponse{}
 attr.Default.DefaultObject(ctx,defaults.ObjectRequest{},&response)
 if response.Diagnostics.HasError(){t.Fatal(response.Diagnostics)}
 if response.PlanValue.Attributes()["display_name"].(types.String).ValueString()!="default value"{t.Fatal("default did not use renamed Go field")}
 var object ModelSettings
 if err:=apijson.DecodeValue(json.RawMessage(`+"`"+`{"apiName":"response value"}`+"`"+`),&object);err!=nil||object.DisplayName.ValueString()!="response value"{t.Fatal("API read lost its original JSON field",err)}
}
`, false, "encoding/json", "github.com/ServalHQ/terraform-provider-serval/internal/apijson", frameworkImport+"types", frameworkImport+"resource/schema/defaults")
}
