package tfgen

import (
	"encoding/json"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestGeneratedLookupResolvesThenReadsFullObject(t *testing.T) {
	text := schemaTestType("string")
	integer := schemaTestType("integer")
	integer.Schema.Format = "int32"
	operation := catalog.CompiledOperation{Role: "resolve", OperationID: "Search", Method: "POST", ReadOnly: true, Path: "/v2/app-resources/search", RequestBodyRequired: true, Inputs: []catalog.CompiledInput{
		{In: "body", Path: []string{"appInstanceIds"}, Attribute: "app_instance_id", Singleton: true, Type: text, Presence: optionalBindingPresence()},
		{In: "body", Path: []string{"externalIds"}, Attribute: "external_id", Singleton: true, Type: text, Presence: optionalBindingPresence()},
		{In: "body", Path: []string{"pageToken"}, Constant: json.RawMessage(`""`), Type: text},
		{In: "body", Path: []string{"pageSize"}, Constant: json.RawMessage(`1000`), Type: integer},
	}, Response: &catalog.CompiledResponse{Items: true, Status: "200", Path: []string{"data"}, Type: &catalog.TerraformType{Kind: "object", Schema: openapi3.NewObjectSchema()}, Fields: []catalog.CompiledField{
		{Attribute: "id", Path: []string{"id"}, Type: text},
		{Attribute: "app_instance_id", Path: []string{"appInstanceId"}, Type: text},
		{Attribute: "external_id", Path: []string{"externalId"}, Type: text},
		{Attribute: "resource_type", Path: []string{"resourceType"}, Type: text},
	}}}
	read := catalog.CompiledOperation{Role: "read", OperationID: "Get", Method: "GET", Path: "/v2/app-resources/{id}", Inputs: []catalog.CompiledInput{{In: "path", Name: "id", Attribute: "id", Type: text, Presence: optionalBindingPresence()}}, Response: &catalog.CompiledResponse{Status: "200", Path: []string{"data"}, Type: operation.Response.Type, Fields: operation.Response.Fields}}
	item := entry{name: "fixture", dataSource: true, lookup: "id", selection: catalog.Lookup{Mode: "id", Attribute: "id", Required: []string{"app_instance_id", "external_id"}, Scope: []string{"app_instance_id"}, Selectors: map[string][]string{"app_instance_id": {"appInstanceId"}, "external_id": {"externalId"}, "resource_type": {"resourceType"}}}, attributes: []catalog.CompiledAttribute{
		{Name: "id", Mode: "optional_computed", Type: text}, {Name: "app_instance_id", Mode: "optional_computed", Type: text}, {Name: "external_id", Mode: "optional_computed", Type: text}, {Name: "resource_type", Mode: "optional_computed", Type: text},
	}, operations: []catalog.CompiledOperation{read, operation}, pagination: &catalog.Pagination{RequestIn: "body", RequestToken: "pageToken", RequestPageSize: "pageSize", PageSize: 1000, ResponseToken: []string{"nextPageToken"}, ItemIdentity: []string{"id"}}}
	metadata := Metadata{"Get": {OperationID: "Get", Method: "GET", Path: read.Path, GoMethod: "SvrelayPublicv2PublicAPIServiceV2GetAppResource", PathParameters: []PathParameter{{Name: "id", GoType: "string"}}}, "Search": {OperationID: "Search", Method: "POST", Path: operation.Path, HasBody: true, GoMethod: "SvrelayPublicv2PublicAPIServiceV2SearchAppResourcesWithBody"}}
	compileBindingsFixture(t, item, metadata, `package fixture
import (
 "context"
 "encoding/json"
 "io"
 "net/http"
 "net/http/httptest"
 "testing"
 "time"
 "github.com/ServalHQ/terraform-provider-serval/internal/apiclient"
 "github.com/ServalHQ/terraform-provider-serval/internal/tfruntime"
 "github.com/hashicorp/terraform-plugin-framework/datasource"
 "github.com/hashicorp/terraform-plugin-framework/tfsdk"
 "github.com/hashicorp/terraform-plugin-framework/types"
)
func TestLookupWire(t *testing.T) {
 ctx:=context.Background()
 attempts:=0
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.Method=="GET" { if r.URL.Path!="/v2/app-resources/canonical-id"{t.Error("wrong canonical GET")};io.WriteString(w,"{\"data\":{\"id\":\"canonical-id\",\"appInstanceId\":\"app /?+=雪\",\"externalId\":\"external /?+=雪\",\"resourceType\":\"group\"}}");return }
  attempts++
  if r.Method!="POST" || r.URL.Path!="/v2/app-resources/search" || r.URL.RawQuery!="" || r.Header.Get("Authorization")!="Bearer synthetic" {t.Error("wrong request method/path/auth")}
  var body struct{App []string `+"`json:\"appInstanceIds\"`"+`; External []string `+"`json:\"externalIds\"`"+`; PageToken *string `+"`json:\"pageToken\"`"+`; PageSize int `+"`json:\"pageSize\"`"+`}
  if err:=json.NewDecoder(r.Body).Decode(&body);err!=nil {t.Fatal(err)}
  if len(body.App)!=1||body.App[0]!="app /?+=雪"||len(body.External)!=1||body.External[0]!="external /?+=雪"||body.PageSize!=1000 {t.Errorf("body bindings lost: %+v",body)}
  w.Header().Set("Content-Type","application/json")
  if attempts==1 {w.WriteHeader(503);io.WriteString(w,"{}");return}
  if attempts==2 {if body.PageToken!=nil{t.Error("initial token was not omitted")};io.WriteString(w,"{\"data\":[{\"id\":\"other\",\"appInstanceId\":\"different-app\",\"externalId\":\"external /?+=雪\",\"resourceType\":\"group\"}],\"nextPageToken\":\"next /?+=雪\"}");return}
  if attempts!=3 || body.PageToken==nil || *body.PageToken!="next /?+=雪" {t.Errorf("body cursor lost or unexpected retry: %+v",body)}
  io.WriteString(w,"{\"data\":[{\"id\":\"canonical-id\",\"appInstanceId\":\"app /?+=雪\",\"externalId\":\"external /?+=雪\",\"resourceType\":\"group\"}]}")
 }))
 defer server.Close()
 client,err:=apiclient.New(apiclient.Config{BaseURL:server.URL,BearerToken:"synthetic",RetryWaitMin:time.Nanosecond,RetryWaitMax:time.Nanosecond});if err!=nil{t.Fatal(err)}
 holder:=&tfruntime.ClientHolder{};holder.Set(client.PAPI)
 source:=NewDataSource(holder)
 state:=tfsdk.State{Schema:Schema(ctx)}
 model:=Model{AppInstanceID:types.StringValue("app /?+=雪"),ExternalID:types.StringValue("external /?+=雪")}
 if diags:=state.Set(ctx,&model);diags.HasError(){t.Fatal(diags)}
 result:=datasource.ReadResponse{State:state}
 source.Read(ctx,datasource.ReadRequest{Config:tfsdk.Config{Schema:state.Schema,Raw:state.Raw}},&result)
 if result.Diagnostics.HasError(){t.Fatal(result.Diagnostics)}
 if diags:=result.State.Get(ctx,&model);diags.HasError(){t.Fatal(diags)}
 if attempts!=3 || model.ID.ValueString()!="canonical-id" || model.ResourceType.ValueString()!="group" || model.AppInstanceID.ValueString()!="app /?+=雪" || model.ExternalID.ValueString()!="external /?+=雪" {t.Fatalf("canonical identity, selectors, retries, or optional omission lost: %+v, attempts=%d",model,attempts)}
}
`)
}
