package tfgen

import (
	"encoding/json"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestConditionalBindingsHonorConfigurationPresence(t *testing.T) {
	text := schemaTestType("string")
	body := openapi3.NewObjectSchema().WithProperty("clearNote", openapi3.NewBoolSchema()).WithProperty("nullNote", openapi3.NewBoolSchema()).WithProperty("clearReference", openapi3.NewBoolSchema())
	op := catalog.CompiledOperation{Role: "create", OperationID: "Create", Method: "POST", Path: "/v2/custom-services", RequestBodyRequired: true, RequestSchema: body,
		Inputs: []catalog.CompiledInput{
			{In: "body", Path: []string{"clearNote"}, Constant: json.RawMessage("true"), When: &catalog.InputCondition{Attribute: "note", State: "empty"}},
			{In: "body", Path: []string{"nullNote"}, Constant: json.RawMessage("true"), When: &catalog.InputCondition{Attribute: "note", State: "null"}},
			{In: "body", Path: []string{"clearReference"}, Constant: json.RawMessage("true"), When: &catalog.InputCondition{Attribute: "reference", State: "null"}},
		},
		Response: &catalog.CompiledResponse{Status: "200", Path: []string{"data"}, Type: &catalog.TerraformType{Kind: "object"}, Fields: []catalog.CompiledField{{Attribute: "id", Path: []string{"id"}, Type: text}}},
	}
	item := entry{name: "fixture", attributes: []catalog.CompiledAttribute{{Name: "note", Mode: "optional_computed", Type: text}, {Name: "reference", Mode: "optional", Type: text}, {Name: "id", Mode: "computed", Type: text}}, operations: []catalog.CompiledOperation{op}}
	metadata := Metadata{"Create": {OperationID: "Create", Method: "POST", Path: op.Path, GoMethod: "SvrelayPublicv2PublicAPIServiceV2CreateCustomServiceWithBody", HasBody: true}}
	compileBindingsFixture(t, item, metadata, `package fixture
import (
 "context"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "testing"
 "github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
 "github.com/hashicorp/terraform-plugin-framework/types"
)
func TestConditionWire(t *testing.T) {
 calls:=make(chan map[string]json.RawMessage, 10)
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  var body map[string]json.RawMessage
  if err:=json.NewDecoder(r.Body).Decode(&body);err!=nil {t.Error(err)}
  calls<-body
  w.Write([]byte("{}"))
 }))
 defer server.Close()
 client,err:=papi.NewClient(server.URL)
 if err!=nil {t.Fatal(err)}
 for _,value:=range []types.String{types.StringUnknown(),types.StringNull(),types.StringValue("")} {
  for _,presence:=range []map[string]bool{nil,{}, {"note":false}} {
   response,err:=Create(context.Background(),client,Model{Note:value,Reference:types.StringNull()},presence)
   if err!=nil {t.Fatal(err)}
   response.Body.Close()
   body:=<-calls
   if len(body)!=1 || string(body["clearReference"])!="true" {t.Fatalf("unmanaged computed value emitted a flag, or optional null did not: %s",body)}
  }
 }
 response,err:=Create(context.Background(),client,Model{Note:types.StringValue(""),Reference:types.StringValue("keep")},map[string]bool{"note":true})
 if err!=nil {t.Fatal(err)}
 response.Body.Close()
 body:=<-calls
 if len(body)!=1 || string(body["clearNote"])!="true" {t.Fatalf("configured empty did not emit flag: %s",body)}
 response,err=Create(context.Background(),client,Model{Note:types.StringUnknown()},map[string]bool{"note":true})
 if response!=nil {response.Body.Close()}
 if err==nil {t.Fatal("configured unknown condition was accepted")}
 select {case <-calls:t.Fatal("configured unknown reached API");default:}
}
`)
}
