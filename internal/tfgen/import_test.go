package tfgen

import (
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestExportExcludesRequestOnlyRequiredScope(t *testing.T) {
	item := entry{name: "scoped", identity: "id", imports: []string{"scope", "id"}, attributes: []catalog.CompiledAttribute{{Name: "id", Mode: "computed"}, {Name: "scope", Mode: "required"}}, operations: []catalog.CompiledOperation{{Role: "read", Response: &catalog.CompiledResponse{Fields: []catalog.CompiledField{{Attribute: "id"}}}}}}
	if exportable(item) {
		t.Fatal("request-only scope advertised as exportable")
	}
	output, err := renderExportRegistry([]entry{item}, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(output), `"serval_scoped"`) || strings.Contains(string(output), `"fixture/resources/scoped"`) {
		t.Fatalf("unsupported export binding emitted: %s", output)
	}
	item.operations[0].Response.Fields = append(item.operations[0].Response.Fields, catalog.CompiledField{Attribute: "scope"})
	if !exportable(item) {
		t.Fatal("fully reconstructible scope not exportable")
	}
}

func TestGeneratedMappedImportScopePreservesOnlyOmission(t *testing.T) {
	stringType := &catalog.TerraformType{Kind: "string", Schema: openapi3.NewStringSchema()}
	item := entry{name: "fixture", identity: "id", imports: []string{"scope", "id"}, attributes: []catalog.CompiledAttribute{
		{Name: "id", Mode: "computed", Type: stringType}, {Name: "scope", Mode: "required", RequiresReplace: true, Type: stringType},
	}}
	metadata := Metadata{}
	for _, role := range []string{"create", "read", "update"} {
		op := catalog.CompiledOperation{Role: role, OperationID: role, Method: "GET", Path: "/v2/custom-services", Response: &catalog.CompiledResponse{Status: "200", Path: []string{"data"}, Fields: []catalog.CompiledField{{Attribute: "id", Path: []string{"id"}, Type: stringType}, {Attribute: "scope", Path: []string{"scope"}, Type: stringType}}}}
		item.operations = append(item.operations, op)
		metadata[role] = OperationMetadata{OperationID: role, Method: "GET", Path: op.Path, GoMethod: "SvrelayPublicv2PublicAPIServiceV2ListCustomServices", ParamsType: "SvrelayPublicv2PublicAPIServiceV2ListCustomServicesParams"}
	}
	compileBindingsFixture(t, item, metadata, `package fixture
import (
 "encoding/json"
 "testing"
 "github.com/hashicorp/terraform-plugin-framework/types"
)
func TestMappedScope(t *testing.T) {
 input:=Model{ID:types.StringValue("id"),Scope:types.StringValue("workspace")}
 for _,decode:=range []func(json.RawMessage,Model)(Model,error){DecodeCreate,DecodeRead,DecodeUpdate} {
  model,err:=decode(json.RawMessage("{\"data\":{\"id\":\"id\"}}"),input)
  if err!=nil || model.Scope.ValueString()!="workspace" {t.Fatalf("omitted scope lost: %+v, %v",model,err)}
  model,err=decode(json.RawMessage("{\"data\":{\"id\":\"id\",\"scope\":\"other\"}}"),input)
  if err!=nil || model.Scope.ValueString()!="other" {t.Fatal("explicit changed scope hidden from runtime validation")}
  model,err=decode(json.RawMessage("{\"data\":{\"scope\":null}}"),input)
  if err!=nil || !model.Scope.IsNull() || !model.ID.IsNull() {t.Fatal("explicit null scope or absent canonical identity was hidden")}
 }
}
`)
}
