package tfgen

import (
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
)

func TestGeneratedCanonicalFieldValidators(t *testing.T) {
	text, integer := schemaTestType("string"), schemaTestType("integer")
	object := &catalog.TerraformType{Kind: "object", Properties: []catalog.Property{{Name: "count", Type: integer}}}
	model, schema, err := RenderSchemas("fixture", false, []catalog.CompiledAttribute{
		{Name: "mode", Mode: "optional", Type: text, AllowedValues: []string{"A", "B"}},
		{Name: "settings", Mode: "optional", Type: object, Fields: map[string]catalog.CompiledFieldOverride{"count": {Minimum: new(int64(2))}}},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	compileSchemaFixture(t, model, schema, `
func TestValidators(t *testing.T) {
 ctx:=context.Background();s:=Schema(ctx)
 if _,diags:=customfield.StructToAttributes[Model](ctx);diags.HasError(){t.Fatal(diags)}
 mode:=s.Attributes["mode"].(schema.StringAttribute)
 bad:=validator.StringResponse{}
 mode.Validators[0].ValidateString(ctx,validator.StringRequest{ConfigValue:types.StringValue("UNSPECIFIED")},&bad)
 if !bad.Diagnostics.HasError(){t.Fatal("canonical values validator missing")}
 good:=validator.StringResponse{}
 mode.Validators[0].ValidateString(ctx,validator.StringRequest{ConfigValue:types.StringValue("A")},&good)
 if good.Diagnostics.HasError(){t.Fatal(good.Diagnostics)}
 count:=s.Attributes["settings"].(schema.SingleNestedAttribute).Attributes["count"].(schema.Int64Attribute)
 tooSmall:=validator.Int64Response{}
 count.Validators[0].ValidateInt64(ctx,validator.Int64Request{ConfigValue:types.Int64Value(1)},&tooSmall)
 if !tooSmall.Diagnostics.HasError(){t.Fatal("nested minimum validator missing")}
}
`, false, frameworkImport+"types", frameworkImport+"schema/validator")
}
