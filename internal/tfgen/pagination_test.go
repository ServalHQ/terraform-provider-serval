package tfgen

import (
	"encoding/json"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestGeneratedListUsesTypedPaginationAndExistingCollectionCodec(t *testing.T) {
	text := schemaTestType("string")
	integer := schemaTestType("integer")
	integer.Schema.Format = "int32"
	itemType := &catalog.TerraformType{Kind: "object", Schema: openapi3.NewObjectSchema(), Properties: []catalog.Property{{Name: "id", Type: text}, {Name: "teamId", Type: text}}}
	listType := &catalog.TerraformType{Kind: "array", Schema: openapi3.NewArraySchema(), Items: itemType}
	operation := catalog.CompiledOperation{Role: "read", OperationID: "List", Method: "GET", Path: "/v2/custom-services", Inputs: []catalog.CompiledInput{
		{In: "query", Name: "teamId", Attribute: "workspace_id", Type: text, Presence: optionalBindingPresence()},
		{In: "query", Name: "pageSize", Constant: json.RawMessage(`1000`), Type: integer},
		{In: "query", Name: "pageToken", Constant: json.RawMessage(`""`), Type: text},
	}, Response: &catalog.CompiledResponse{Status: "200", Type: &catalog.TerraformType{Kind: "object"}, Fields: []catalog.CompiledField{{Attribute: "items", Path: []string{"data"}, Type: listType}}}}
	item := entry{name: "fixture", dataSource: true, attributes: []catalog.CompiledAttribute{
		{Name: "workspace_id", Mode: "optional", Type: text},
		{Name: "items", Mode: "computed", Collection: "list", Type: listType, Fields: map[string]catalog.CompiledFieldOverride{"teamId": {Name: "workspace_id"}}},
	}, operations: []catalog.CompiledOperation{operation}, pagination: &catalog.Pagination{RequestToken: "pageToken", RequestPageSize: "pageSize", PageSize: 1000, ItemsAttribute: "items", ResponseToken: []string{"nextPageToken"}, ItemIdentity: []string{"id"}}}
	metadata := Metadata{"List": {OperationID: "List", Method: "GET", Path: operation.Path, GoMethod: "SvrelayPublicv2PublicAPIServiceV2ListCustomServices", ParamsType: "SvrelayPublicv2PublicAPIServiceV2ListCustomServicesParams", Parameters: []ParameterMetadata{
		{In: "query", Name: "teamId", GoName: "TeamId", GoType: "*string"},
		{In: "query", Name: "pageSize", GoName: "PageSize", GoType: "*int32"},
		{In: "query", Name: "pageToken", GoName: "PageToken", GoType: "*string"},
	}}}
	compileBindingsFixture(t, item, metadata, `package fixture
import (
 "context"
 "io"
 "net/http"
 "net/http/httptest"
 "testing"
 "github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
 "github.com/ServalHQ/terraform-provider-serval/internal/tfruntime"
 "github.com/hashicorp/terraform-plugin-framework/datasource"
 "github.com/hashicorp/terraform-plugin-framework/tfsdk"
 "github.com/hashicorp/terraform-plugin-framework/types"
)
func TestListWire(t *testing.T) {
 ctx:=context.Background()
 if diags:=Schema(ctx).ValidateImplementation(ctx);diags.HasError(){t.Fatal(diags)}
 calls:=0
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  calls++
  if r.Method!="GET" || r.URL.Path!="/v2/custom-services" {t.Errorf("unexpected operation: %s %s",r.Method,r.URL.Path)}
  q:=r.URL.Query()
  if q.Get("teamId")!="workspace /?+=雪" || q.Get("pageSize")!="1000" {t.Errorf("filter/page size lost: %v",q)}
  w.Header().Set("Content-Type","application/json")
  switch calls {
  case 1:
   if _,exists:=q["pageToken"];exists {t.Error("initial cursor must be omitted")}
   io.WriteString(w,"{\"data\":[{\"id\":\"second\",\"teamId\":\"owner-b\"}],\"nextPageToken\":\"next /?+=雪\"}")
  case 2:
   if q.Get("pageToken")!="next /?+=雪" {t.Errorf("cursor incorrectly encoded: %v",q)}
   io.WriteString(w,"{\"data\":[{\"id\":\"first\",\"teamId\":\"owner-a\"}]}")
  default:t.Error("unexpected extra request")
  }
 }))
 defer server.Close()
 client,err:=papi.NewClient(server.URL);if err!=nil{t.Fatal(err)}
 holder:=&tfruntime.ClientHolder{};holder.Set(client)
 source:=NewDataSource(holder)
 state:=tfsdk.State{Schema:Schema(ctx)}
 model:=Model{WorkspaceID:types.StringValue("workspace /?+=雪")}
 if diags:=state.Set(ctx,&model);diags.HasError(){t.Fatal(diags)}
 result:=datasource.ReadResponse{State:state}
 source.Read(ctx,datasource.ReadRequest{Config:tfsdk.Config{Schema:state.Schema,Raw:state.Raw}},&result)
 if result.Diagnostics.HasError(){t.Fatal(result.Diagnostics)}
 if diags:=result.State.Get(ctx,&model);diags.HasError(){t.Fatal(diags)}
 var rows []ModelItemsItem
 if diags:=model.Items.ElementsAs(ctx,&rows,false);diags.HasError(){t.Fatal(diags)}
 if len(rows)!=2 || rows[0].ID.ValueString()!="first" || rows[0].WorkspaceID.ValueString()!="owner-a" || rows[1].ID.ValueString()!="second" || model.WorkspaceID.ValueString()!="workspace /?+=雪" {t.Fatalf("list decode/sort/rename/input preservation failed: %+v",model)}
}

`)
}

func TestGeneratedSinglePageListUsesTypedOperation(t *testing.T) {
	text := schemaTestType("string")
	itemType := &catalog.TerraformType{Kind: "object", Schema: openapi3.NewObjectSchema(), Properties: []catalog.Property{{Name: "id", Type: text}}}
	listType := &catalog.TerraformType{Kind: "array", Schema: openapi3.NewArraySchema(), Items: itemType}
	operation := catalog.CompiledOperation{Role: "read", OperationID: "List", Method: "GET", Path: "/v2/approval-procedures", Inputs: []catalog.CompiledInput{
		{In: "query", Name: "teamId", Attribute: "workspace_id", Type: text, Required: true, Presence: &catalog.CompiledPresence{Omitted: "error", Null: "reject", Empty: "reject"}},
	}, Response: &catalog.CompiledResponse{Status: "200", Type: &catalog.TerraformType{Kind: "object"}, Fields: []catalog.CompiledField{{Attribute: "items", Path: []string{"data"}, Type: listType}}}}
	item := entry{name: "fixture", dataSource: true, attributes: []catalog.CompiledAttribute{
		{Name: "workspace_id", Mode: "required", Type: text},
		{Name: "items", Mode: "computed", Collection: "list", Type: listType},
	}, operations: []catalog.CompiledOperation{operation}, pagination: &catalog.Pagination{Mode: "single_page", ItemsAttribute: "items", ItemIdentity: []string{"id"}}}
	metadata := Metadata{"List": {OperationID: "List", Method: "GET", Path: operation.Path, GoMethod: "SvrelayPublicv2PublicAPIServiceV2ListApprovalProcedures", ParamsType: "SvrelayPublicv2PublicAPIServiceV2ListApprovalProceduresParams", Parameters: []ParameterMetadata{
		{In: "query", Name: "teamId", GoName: "TeamId", GoType: "string"},
	}}}
	compileBindingsFixture(t, item, metadata, `package fixture
import (
 "context"
 "io"
 "net/http"
 "net/http/httptest"
 "testing"
 "github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
 "github.com/ServalHQ/terraform-provider-serval/internal/tfruntime"
 "github.com/hashicorp/terraform-plugin-framework/datasource"
 "github.com/hashicorp/terraform-plugin-framework/tfsdk"
 "github.com/hashicorp/terraform-plugin-framework/types"
)
func TestSinglePageWire(t *testing.T) {
 ctx:=context.Background()
 calls:=0
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  calls++
  if r.Method!="GET" || r.URL.Path!="/v2/approval-procedures" {t.Errorf("unexpected operation: %s %s",r.Method,r.URL.Path)}
  q:=r.URL.Query()
  if len(q)!=1 || q.Get("teamId")!="workspace /?+=雪" {t.Errorf("scope lost or pagination invented: %v",q)}
  w.Header().Set("Content-Type","application/json")
  io.WriteString(w,"{\"data\":[{\"id\":\"z\"},{\"id\":\"a\"}]}")
 }))
 defer server.Close()
 client,err:=papi.NewClient(server.URL);if err!=nil{t.Fatal(err)}
 holder:=&tfruntime.ClientHolder{};holder.Set(client)
 source:=NewDataSource(holder)
 state:=tfsdk.State{Schema:Schema(ctx)}
 model:=Model{WorkspaceID:types.StringValue("workspace /?+=雪")}
 if diags:=state.Set(ctx,&model);diags.HasError(){t.Fatal(diags)}
 result:=datasource.ReadResponse{State:state}
 source.Read(ctx,datasource.ReadRequest{Config:tfsdk.Config{Schema:state.Schema,Raw:state.Raw}},&result)
 if result.Diagnostics.HasError(){t.Fatal(result.Diagnostics)}
 if diags:=result.State.Get(ctx,&model);diags.HasError(){t.Fatal(diags)}
 var rows []ModelItemsItem
 if diags:=model.Items.ElementsAs(ctx,&rows,false);diags.HasError(){t.Fatal(diags)}
 if calls!=1 || len(rows)!=2 || rows[0].ID.ValueString()!="a" || rows[1].ID.ValueString()!="z" {t.Fatalf("single-page read failed: calls=%d rows=%+v",calls,rows)}
}
`)
}
