package tfgen

import (
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestGeneratedIntegerStringResponseBindings(t *testing.T) {
	integer := &openapi3.Schema{Type: &openapi3.Types{"integer", "string", "null"}, Format: "int64"}
	shape, err := catalog.ObjectProjection(openapi3.NewObjectSchema().WithProperty("sequenceNumber", integer).WithProperty("samples", openapi3.NewArraySchema().WithItems(integer)).WithProperty("label", openapi3.NewStringSchema()))
	if err != nil {
		t.Fatal(err)
	}
	operation := catalog.CompiledOperation{Role: "read", OperationID: "List", Method: "GET", Path: "/v2/custom-services", Response: &catalog.CompiledResponse{
		Status: "200", Path: []string{"data"}, Type: shape,
		Fields: []catalog.CompiledField{{Attribute: "settings", Path: []string{"settings"}, Type: shape}, {Attribute: "revision", FromRoot: true, Path: []string{"revision"}, Type: shape.Properties[2].Type}},
	}}
	item := entry{name: "fixture", dataSource: true, attributes: []catalog.CompiledAttribute{
		{Name: "settings", Mode: "computed", Type: shape}, {Name: "revision", Mode: "computed", Type: shape.Properties[2].Type},
	}, operations: []catalog.CompiledOperation{operation}}
	metadata := Metadata{"List": {OperationID: "List", Method: "GET", Path: operation.Path,
		GoMethod: "SvrelayPublicv2PublicAPIServiceV2ListCustomServices", ParamsType: "SvrelayPublicv2PublicAPIServiceV2ListCustomServicesParams",
	}}
	compileBindingsFixture(t, item, metadata, `package fixture
import (
 "context"
 "encoding/json"
 "testing"
 "github.com/ServalHQ/terraform-provider-serval/internal/apijson"
)
func TestNumbers(t *testing.T) {
 model,err:=DecodeRead(json.RawMessage(`+"`"+`{"revision":"9223372036854775807","data":{"settings":{"sequenceNumber":"9007199254740993","samples":["-9223372036854775808",42,null],"label":"123"}}}`+"`"+`),Model{})
 if err!=nil {t.Fatal(err)}
 if model.Revision.ValueInt64()!=9223372036854775807 {t.Fatal("root field lost numeric precision")}
 raw,included,err:=apijson.EncodeInput(context.Background(),model.Settings,true,apijson.Presence{Omitted:"omit",Null:"reject",Empty:"send"},nil)
 if err!=nil||!included||string(raw)!=`+"`"+`{"label":"123","samples":[-9223372036854775808,42,null],"sequenceNumber":9007199254740993}`+"`"+` {t.Fatalf("response shape or precision changed: %s, %v",raw,err)}
 if _,err=DecodeRead(json.RawMessage(`+"`"+`{"data":{"settings":{"sequenceNumber":"1.5"}}}`+"`"+`),model);err==nil {t.Fatal("fractional integer accepted")}
}
`)
}
