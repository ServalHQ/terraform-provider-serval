package tfgen

import (
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
)

func TestGeneratedEmptyViewPreservesRootIdentityAndClearsConfiguration(t *testing.T) {
	text := schemaTestType("string")
	operation := catalog.CompiledOperation{
		Role: "read", OperationID: "Get", Method: "GET", Path: "/v2/custom-services/{id}",
		Inputs: []catalog.CompiledInput{{In: "path", Name: "id", Attribute: "id", Type: text, Presence: optionalBindingPresence()}},
		Response: &catalog.CompiledResponse{
			Status: "200", Path: []string{"publication", "data"}, NullView: "empty", Type: &catalog.TerraformType{Kind: "object"},
			Fields: []catalog.CompiledField{
				{Attribute: "id", FromRoot: true, Path: []string{"data", "id"}, Type: text},
				{Attribute: "name", Path: []string{"name"}, Type: text},
			},
		},
	}
	item := entry{name: "fixture", dataSource: true, attributes: []catalog.CompiledAttribute{
		{Name: "id", Mode: "required", Type: text}, {Name: "name", Mode: "computed", Type: text},
	}, operations: []catalog.CompiledOperation{operation}}
	metadata := Metadata{"Get": {OperationID: "Get", Method: "GET", Path: operation.Path,
		GoMethod: "SvrelayPublicv2PublicAPIServiceV2GetCustomService", PathParameters: []PathParameter{{Name: "id", GoType: "string"}},
	}}
	compileBindingsFixture(t, item, metadata, `package fixture
import (
 "testing"
 "github.com/hashicorp/terraform-plugin-framework/types"
)
func TestPublicationView(t *testing.T) {
 prior:=Model{ID:types.StringValue("object-1"),Name:types.StringValue("old published name")}
 for _,raw:=range []string{
  "{\"data\":{\"id\":\"object-1\",\"name\":\"draft name\"},\"publication\":{}}",
  "{\"data\":{\"id\":\"object-1\",\"name\":\"draft name\"},\"publication\":{\"data\":null}}",
 } {
  result,err:=DecodeRead([]byte(raw),prior)
  if err!=nil || result.ID.ValueString()!="object-1" || !result.Name.IsNull(){t.Fatalf("unpublished read lost identity or retained config: %#v %v",result,err)}
 }
 result,err:=DecodeRead([]byte("{\"data\":{\"id\":\"object-1\",\"name\":\"draft name\"},\"publication\":{\"data\":{\"name\":\"published name\"}}}"),prior)
 if err!=nil || result.Name.ValueString()!="published name"{t.Fatalf("draft contaminated publication: %#v %v",result,err)}
 if _,err:=DecodeRead([]byte("{\"data\":{\"id\":\"object-1\"}}"),prior);err==nil{t.Fatal("unsupported publication view accepted")}
}
`)
}
