package tfgen

import (
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestGeneratedResponseAlignmentPreservesDuplicatesAndRemoteDrift(t *testing.T) {
	text, integer := schemaTestType("string"), schemaTestType("integer")
	write := &catalog.TerraformType{Kind: "array", Items: &catalog.TerraformType{Kind: "object", Schema: openapi3.NewObjectSchema(), Properties: []catalog.Property{{Name: "externalId", Type: text, Required: true}, {Name: "offset", Type: integer, Required: true}}}}
	read := &catalog.TerraformType{Kind: "array", Items: &catalog.TerraformType{Kind: "object", Schema: openapi3.NewObjectSchema(), Properties: []catalog.Property{{Name: "externalId", Type: text}, {Name: "offset", Type: integer}, {Name: "remoteId", Type: text}}}}
	response := &catalog.CompiledResponse{Status: "200", Path: []string{"data"}, Type: &catalog.TerraformType{Kind: "object"}, Fields: []catalog.CompiledField{{Attribute: "rows", Path: []string{"rows"}, Type: read}}}
	input := catalog.CompiledInput{In: "body", Path: []string{"rows"}, Attribute: "rows", Type: write, Presence: optionalBindingPresence()}
	item := entry{name: "fixture", attributes: []catalog.CompiledAttribute{{Name: "rows", Mode: "optional_computed", Collection: "list", AlignBy: []string{"external_key", "offset"}, Type: read, Fields: map[string]catalog.CompiledFieldOverride{"externalId": {Name: "external_key", Mode: "required"}, "offset": {Mode: "required"}}}}, operations: []catalog.CompiledOperation{
		{Role: "create", OperationID: "Create", Method: "POST", Path: "/v2/custom-services", Inputs: []catalog.CompiledInput{input}, Response: response},
		{Role: "read", OperationID: "Read", Method: "GET", Path: "/v2/custom-services", Response: response},
		{Role: "update", OperationID: "Update", Method: "POST", Path: "/v2/custom-services", Inputs: []catalog.CompiledInput{input}, Response: response},
	}}
	metadata := Metadata{
		"Create": {OperationID: "Create", Method: "POST", Path: "/v2/custom-services", GoMethod: "SvrelayPublicv2PublicAPIServiceV2CreateCustomServiceWithBody", HasBody: true},
		"Read":   {OperationID: "Read", Method: "GET", Path: "/v2/custom-services", GoMethod: "SvrelayPublicv2PublicAPIServiceV2ListCustomServices", ParamsType: "SvrelayPublicv2PublicAPIServiceV2ListCustomServicesParams"},
		"Update": {OperationID: "Update", Method: "POST", Path: "/v2/custom-services", GoMethod: "SvrelayPublicv2PublicAPIServiceV2CreateCustomServiceWithBody", HasBody: true},
	}
	compileBindingsFixture(t, item, metadata, `package fixture
import (
 "context"
 "encoding/json"
 "reflect"
 "testing"
 "github.com/ServalHQ/terraform-provider-serval/internal/apijson"
 "github.com/ServalHQ/terraform-provider-serval/internal/customfield"
 "github.com/hashicorp/terraform-plugin-framework/attr"
 "github.com/hashicorp/terraform-plugin-framework/types"
)
func TestDecodedAlignment(t *testing.T) {
 var prior Model
 if err:=apijson.DecodeValue(json.RawMessage("{\"rows\":[{\"externalId\":\"b\",\"offset\":2},{\"externalId\":\"a\",\"offset\":1},{\"externalId\":\"a\",\"offset\":1}]}"),&prior);err!=nil{t.Fatal(err)}
 data:=json.RawMessage("{\"data\":{\"rows\":[{\"externalId\":\"a\",\"offset\":1,\"remoteId\":\"a1\"},{\"externalId\":\"a\",\"offset\":1,\"remoteId\":\"a2\"},{\"externalId\":\"b\",\"offset\":2,\"remoteId\":\"b\"},{\"externalId\":\"new\",\"offset\":3,\"remoteId\":\"new\"}]}}")
 for _,decode:=range []func(json.RawMessage,Model)(Model,error){DecodeCreate,DecodeRead,DecodeUpdate} {
  result,err:=decode(data,prior);if err!=nil{t.Fatal(err)}
  var ids []string
  for _,row:=range result.Rows.Elements(){ids=append(ids,row.(interface{Attributes()map[string]attr.Value}).Attributes()["remote_id"].(types.String).ValueString())}
  if !reflect.DeepEqual(ids,[]string{"b","a1","a2","new"}) {t.Fatalf("duplicate/drift rows lost or renamed keys ignored: %v",ids)}
 }
 imported,err:=DecodeRead(data,Model{});if err!=nil{t.Fatal(err)}
 first:=imported.Rows.Elements()[0].(interface{Attributes()map[string]attr.Value}).Attributes()["remote_id"].(types.String).ValueString()
 if first!="a1" {t.Fatal("import order changed")}
 var invalid Model
 if _,err:=DecodeRead(json.RawMessage("{\"data\":{\"rows\":[{\"externalId\":null,\"offset\":1}]}}"),invalid);err==nil{t.Fatal("invalid required response tuple accepted")}
 unknown:=Model{Rows:customfield.NewListMust[customfield.NestedObject[ModelRowsItem]](context.Background(),[]attr.Value{customfield.NewObjectMust(context.Background(),&ModelRowsItem{ExternalKey:types.StringUnknown(),Offset:types.Int64Value(1)})})}
 if response,err:=Create(context.Background(),nil,unknown,map[string]bool{"rows":true});err==nil||response!=nil{t.Fatal("configured unknown tuple reached API")}
}
`)
}
