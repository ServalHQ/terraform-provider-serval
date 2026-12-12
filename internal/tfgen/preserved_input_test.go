package tfgen

import (
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
)

func TestGeneratedPreservedInputSelectsViewAndImport(t *testing.T) {
	text := schemaTestType("string")
	operation := catalog.CompiledOperation{
		Role: "read", OperationID: "Get", Method: "GET", Path: "/v2/custom-services/{id}",
		Inputs: []catalog.CompiledInput{{In: "path", Name: "id", Attribute: "id", Type: text, Presence: optionalBindingPresence()}},
		Response: &catalog.CompiledResponse{
			Status: "200", Path: []string{"publication", "data"}, NullView: "empty", Type: &catalog.TerraformType{Kind: "object"},
			PathWhen: &catalog.ResponsePathWhen{Attribute: "selected", Value: false, Path: []string{"data"}},
			Fields: []catalog.CompiledField{
				{Attribute: "id", FromRoot: true, Path: []string{"data", "id"}, Type: text},
				{Attribute: "name", Path: []string{"name"}, Type: text},
			},
		},
	}
	item := entry{name: "fixture", identity: "id", importOptional: []string{"selected"}, attributes: []catalog.CompiledAttribute{
		{Name: "id", Mode: "computed", Type: text}, {Name: "name", Mode: "computed", Type: text},
		{Name: "selected", Mode: "optional_computed", Type: schemaTestType("boolean"), Default: []byte("true"), PreserveInput: true},
	}, operations: []catalog.CompiledOperation{operation}}
	metadata := Metadata{"Get": {OperationID: "Get", Method: "GET", Path: operation.Path,
		GoMethod: "SvrelayPublicv2PublicAPIServiceV2GetCustomService", PathParameters: []PathParameter{{Name: "id", GoType: "string"}},
	}}
	compileBindingsFixture(t, item, metadata, `package fixture
import (
 "testing"
 "github.com/hashicorp/terraform-plugin-framework/types"
)
func TestConditionalView(t *testing.T) {
 raw:=[]byte("{\"data\":{\"id\":\"object-1\",\"name\":\"editable\",\"selected\":true},\"publication\":{\"data\":{\"name\":\"live\"}}}")
 for _,selected:=range []types.Bool{types.BoolNull(),types.BoolValue(true),types.BoolValue(false)} {
  result,err:=DecodeRead(raw,Model{Selected:selected})
  if err!=nil {t.Fatal(err)}
  wantName,wantSelected:="live",true
  if !selected.IsNull()&&!selected.ValueBool(){wantName,wantSelected="editable",false}
  if result.ID.ValueString()!="object-1"||result.Name.ValueString()!=wantName||result.Selected.ValueBool()!=wantSelected||result.Selected.IsNull(){t.Fatalf("wrong view or overwritten input: %#v",result)}
 }
 if _,err:=DecodeRead(raw,Model{Selected:types.BoolUnknown()});err==nil{t.Fatal("unknown selector accepted")}
 for _,raw:=range []string{"{}","{\"data\":null}","{\"data\":[]}"} {
  if _,err:=DecodeRead([]byte(raw),Model{Selected:types.BoolValue(false)});err==nil{t.Fatalf("malformed editable view accepted: %s",raw)}
 }
 result,err:=DecodeRead([]byte("{\"data\":{\"id\":\"object-1\"},\"publication\":{}}"),Model{})
 if err!=nil||!result.Name.IsNull()||!result.Selected.ValueBool(){t.Fatalf("empty default view changed: %#v %v",result,err)}
}
func TestOptionalImport(t *testing.T) {
 for _,test:=range []struct{input string; selected bool}{{"object-1",true},{"object-1/true",true},{"object-1/false",false},{"object%2F1/false",false}} {
  result,diagnostics:=importModel(test.input)
  if diagnostics.HasError()||result.ID.IsNull()||result.Selected.IsNull()||result.Selected.ValueBool()!=test.selected{t.Fatalf("bad import %q: %#v %v",test.input,result,diagnostics)}
 }
 for _,invalid:=range []string{"","/false","object-1/maybe","object-1/false/extra"} {
  if _,diagnostics:=importModel(invalid);!diagnostics.HasError(){t.Fatalf("invalid import accepted: %q",invalid)}
 }
}
`)
}
