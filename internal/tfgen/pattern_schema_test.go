package tfgen

import (
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
)

func TestGeneratedStringPatternRejectsNoncanonicalWhitespace(t *testing.T) {
	pattern := `^[^\pZ\s\x{85}\x{B}](?:[\s\S]*[^\pZ\s\x{85}\x{B}])?$`
	model, schema, err := RenderSchemas("fixture", false, []catalog.CompiledAttribute{{Name: "name", Mode: "optional", Type: schemaTestType("string"), Pattern: pattern}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	compileSchemaFixture(t, model, schema, `
func TestPattern(t *testing.T) {
 ctx:=context.Background()
 if _,d:=customfield.StructToAttributes[Model](ctx);d.HasError(){t.Fatal(d)}
 field:=Schema(ctx).Attributes["name"].(schema.StringAttribute)
 for _,tc:=range []struct{value string;invalid bool}{
  {"group",false},{"Group α",false},{"a\nb",false},{"",true},{" group",true},{"group ",true},{"\vgroup",true},{"group\u0085",true},{"\u00a0group",true},{"group\u2007",true},{"group\u2028",true},{"\u3000",true},
 } {
  diagnostics:=validator.StringResponse{}
  for _,check:=range field.Validators {check.ValidateString(ctx,validator.StringRequest{Path:path.Root("name"),ConfigValue:types.StringValue(tc.value)},&diagnostics)}
  if diagnostics.Diagnostics.HasError()!=tc.invalid{t.Fatalf("value=%q invalid=%t diagnostics=%v",tc.value,tc.invalid,diagnostics.Diagnostics)}
 }
 for _,value:=range []types.String{types.StringNull(),types.StringUnknown()} {
  diagnostics:=validator.StringResponse{}
  for _,check:=range field.Validators {check.ValidateString(ctx,validator.StringRequest{Path:path.Root("name"),ConfigValue:value},&diagnostics)}
  if diagnostics.Diagnostics.HasError(){t.Fatal("unset/unknown value rejected",diagnostics.Diagnostics)}
 }
}
`, false, "github.com/hashicorp/terraform-plugin-framework/schema/validator", "github.com/hashicorp/terraform-plugin-framework/path", "github.com/hashicorp/terraform-plugin-framework/types")
}
