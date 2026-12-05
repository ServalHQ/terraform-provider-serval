package tfgen

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestGeneratedTypedQueryBindings(t *testing.T) {
	text := schemaTestType("string")
	integer := schemaTestType("integer")
	integer.Schema.Format = "int32"
	operation := catalog.CompiledOperation{
		Role: "read", OperationID: "List", Method: "GET", Path: "/v2/custom-services",
		Inputs: []catalog.CompiledInput{
			{In: "query", Name: "teamId", Attribute: "workspace_id", Type: text, Presence: optionalBindingPresence()},
			{In: "query", Name: "pageSize", Attribute: "page_size", Type: integer, Presence: optionalBindingPresence()},
		},
		Response: &catalog.CompiledResponse{Status: "200", Path: []string{"result", "object"}, Type: &catalog.TerraformType{Kind: "object"}, Fields: []catalog.CompiledField{
			{Attribute: "id", FromRoot: true, Path: []string{"metadata", "canonicalID"}, Type: text},
			{Attribute: "name", Path: []string{"displayName"}, Type: text},
		}},
	}
	item := entry{name: "fixture", dataSource: true, attributes: []catalog.CompiledAttribute{
		{Name: "workspace_id", Mode: "optional", Type: text},
		{Name: "page_size", Mode: "optional", Type: integer},
		{Name: "id", Mode: "computed", Type: text},
		{Name: "name", Mode: "computed", Type: text},
	}, operations: []catalog.CompiledOperation{operation}}
	metadata := Metadata{"List": {OperationID: "List", Method: "GET", Path: operation.Path,
		GoMethod: "SvrelayPublicv2PublicAPIServiceV2ListCustomServices", ParamsType: "SvrelayPublicv2PublicAPIServiceV2ListCustomServicesParams",
		Parameters: []ParameterMetadata{{In: "query", Name: "teamId", GoName: "TeamId", GoType: "*string"}, {In: "query", Name: "pageSize", GoName: "PageSize", GoType: "*int32"}},
	}}
	compileBindingsFixture(t, item, metadata, `package fixture
import (
 "context"
 "io"
 "net/http"
 "net/http/httptest"
 "net/url"
 "strings"
 "testing"
 "github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
 "github.com/hashicorp/terraform-plugin-framework/types"
)
func TestQueryWire(t *testing.T) {
 requests:=make(chan url.Values,8)
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
   if r.Method!="GET" || r.URL.Path!="/v2/custom-services" {t.Errorf("unexpected request: %s %s",r.Method,r.URL.Path)}
   requests<-r.URL.Query()
   w.Header().Set("Content-Type","application/json")
   io.WriteString(w,"{\"metadata\":{\"canonicalID\":\"canonical-1\"},\"result\":{\"object\":{\"displayName\":\"read name\"}}}")
 }))
 defer server.Close()
 client,err:=papi.NewClient(server.URL)
 if err!=nil {t.Fatal(err)}
 ctx:=context.Background()
 call:=func(model Model,presence map[string]bool) Model {
   response,err:=Read(ctx,client,model,presence)
   if err!=nil {t.Fatal(err)}
   defer response.Body.Close()
   body,err:=io.ReadAll(response.Body)
   if err!=nil {t.Fatal(err)}
   result,err:=DecodeRead(body,model)
   if err!=nil {t.Fatal(err)}
   return result
 }
 model:=Model{WorkspaceID:types.StringValue("workspace /?+=雪"),PageSize:types.Int64Value(17)}
 result:=call(model,nil)
 query:=<-requests
 if len(query)!=2 || query.Get("teamId")!="workspace /?+=雪" || query.Get("pageSize")!="17" {t.Fatalf("wrong typed query: %#v",query)}
 if result.ID.ValueString()!="canonical-1" || result.Name.ValueString()!="read name" || result.WorkspaceID.ValueString()!=model.WorkspaceID.ValueString() {t.Fatalf("response/root field mapping or scope preservation failed: %#v",result)}
 call(Model{},nil)
 if query=<-requests;len(query)!=0 {t.Fatalf("omitted inputs emitted query values: %#v",query)}
 call(model,map[string]bool{"workspace_id":false,"page_size":false})
 if query=<-requests;len(query)!=0 {t.Fatalf("presence override was ignored: %#v",query)}
 for _,invalid:=range []types.Int64{types.Int64Value(2147483648),types.Int64Value(-2147483649),types.Int64Unknown()} {
   response,err:=Read(ctx,client,Model{PageSize:invalid},nil)
   if response!=nil {response.Body.Close()}
   if err==nil || !strings.Contains(err.Error(),"page_size") {t.Fatalf("invalid int32 must fail with attribute diagnostic: %v",err)}
   select {case query:=<-requests:t.Fatalf("invalid int32 reached HTTP: %#v",query);default:}
 }
}
`)
}

func TestGeneratedEmptyRequestBodyPresence(t *testing.T) {
	text := schemaTestType("string")
	input := catalog.CompiledInput{In: "body", Path: []string{"note"}, Attribute: "note", Type: text, Presence: optionalBindingPresence()}
	response := &catalog.CompiledResponse{Status: "200", Path: []string{"data"}, Type: &catalog.TerraformType{Kind: "object"}, Fields: []catalog.CompiledField{{Attribute: "id", Path: []string{"id"}, Type: text}}}
	item := entry{name: "fixture", attributes: []catalog.CompiledAttribute{{Name: "note", Mode: "optional", Type: text}, {Name: "id", Mode: "computed", Type: text}}, operations: []catalog.CompiledOperation{
		{Role: "create", OperationID: "Optional", Method: "POST", Path: "/v2/custom-services", Inputs: []catalog.CompiledInput{input}, RequestSchema: openapi3.NewObjectSchema(), Response: response},
		{Role: "update", OperationID: "Required", Method: "POST", Path: "/v2/custom-services", Inputs: []catalog.CompiledInput{input}, RequestSchema: openapi3.NewObjectSchema(), RequestBodyRequired: true, Response: response},
	}}
	metadata := Metadata{}
	for _, operation := range item.operations {
		metadata[operation.OperationID] = OperationMetadata{OperationID: operation.OperationID, Method: operation.Method, Path: operation.Path, GoMethod: "SvrelayPublicv2PublicAPIServiceV2CreateCustomServiceWithBody", HasBody: true}
	}
	compileBindingsFixture(t, item, metadata, `package fixture
import (
 "context"
 "io"
 "net/http"
 "net/http/httptest"
 "testing"
 "github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
 "github.com/hashicorp/terraform-plugin-framework/types"
)
func TestEmptyBodyWire(t *testing.T) {
 type captured struct{body string;length int64}
 requests:=make(chan captured,4)
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
   body,err:=io.ReadAll(r.Body)
   if err!=nil {t.Error(err)}
   requests<-captured{body:string(body),length:r.ContentLength}
   io.WriteString(w,"{\"data\":{\"id\":\"id-1\"}}")
 }))
 defer server.Close()
 client,err:=papi.NewClient(server.URL)
 if err!=nil {t.Fatal(err)}
 ctx:=context.Background()
 response,err:=Create(ctx,client,Model{},nil)
 if err!=nil {t.Fatal(err)}
 response.Body.Close()
 if got:=<-requests;got.body!="" || got.length!=0 {t.Fatalf("optional omitted body was materialized: %#v",got)}
 response,err=Update(ctx,client,Model{},nil)
 if err!=nil {t.Fatal(err)}
 response.Body.Close()
 if got:=<-requests;got.body!="{}" || got.length!=2 {t.Fatalf("required empty body was lost: %#v",got)}
 response,err=Create(ctx,client,Model{Note:types.StringValue("written")},nil)
 if err!=nil {t.Fatal(err)}
 response.Body.Close()
 if got:=<-requests;got.body!="{\"note\":\"written\"}" {t.Fatalf("optional body failed to materialize for supplied input: %#v",got)}
}
`)
}

func TestGeneratedNestedBindingsAndProjection(t *testing.T) {
	text := schemaTestType("string")
	readOnly := schemaTestType("string")
	readOnly.Schema.ReadOnly = true
	settings := &catalog.TerraformType{Kind: "object", Schema: openapi3.NewObjectSchema(), Properties: []catalog.Property{
		{Name: "displayName", Required: true, Type: text},
		{Name: "targetIds", Type: &catalog.TerraformType{Kind: "array", Schema: openapi3.NewArraySchema(), Items: text}},
		{Name: "serverId", Required: true, Type: readOnly},
	}}
	operation := catalog.CompiledOperation{Role: "create", OperationID: "Create", Method: "POST", Path: "/v2/custom-services", RequestBodyRequired: true, Inputs: []catalog.CompiledInput{
		{In: "body", Path: []string{"request", "configuration"}, Attribute: "settings", Type: settings, Presence: &catalog.CompiledPresence{Omitted: "error", Null: "reject", Empty: "reject"}},
		{In: "body", Path: []string{"request", "labels", "name"}, Attribute: "label", Type: text, Presence: optionalBindingPresence()},
		{In: "body", Path: []string{"request", "mode"}, Type: text, Constant: json.RawMessage(`"replace"`)},
		{In: "body", Path: []string{"revision"}, Type: schemaTestType("integer"), Constant: json.RawMessage(`9007199254740993`)},
	}, Response: &catalog.CompiledResponse{Status: "200", Path: []string{"payload", "resource"}, Type: &catalog.TerraformType{Kind: "object"}, Fields: []catalog.CompiledField{
		{Attribute: "id", FromRoot: true, Path: []string{"meta", "canonicalID"}, Type: text},
		{Attribute: "settings", Path: []string{"settings"}, Type: settings},
		{Attribute: "label", Path: []string{"labels", "name"}, Type: text},
	}}}
	item := entry{name: "fixture", attributes: []catalog.CompiledAttribute{{Name: "id", Mode: "computed", Type: text}, {Name: "settings", Mode: "required", Type: settings}, {Name: "label", Mode: "optional", Type: text}}, operations: []catalog.CompiledOperation{operation}}
	metadata := Metadata{"Create": {OperationID: "Create", Method: "POST", Path: operation.Path, GoMethod: "SvrelayPublicv2PublicAPIServiceV2CreateCustomServiceWithBody", HasBody: true}}
	compileBindingsFixture(t, item, metadata, `package fixture
import (
 "context"
 "encoding/json"
 "io"
 "net/http"
 "net/http/httptest"
 "testing"
 "github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
 "github.com/ServalHQ/terraform-provider-serval/internal/customfield"
 "github.com/hashicorp/terraform-plugin-framework/attr"
 "github.com/hashicorp/terraform-plugin-framework/resource/schema"
 "github.com/hashicorp/terraform-plugin-framework/types"
)
func TestNestedWire(t *testing.T) {
 ctx:=context.Background()
 settingsSchema:=Schema(ctx).Attributes["settings"].(schema.SingleNestedAttribute)
 if !settingsSchema.Attributes["server_id"].IsComputed() {t.Fatal("read-only child exposed as configurable")}
 requests:=make(chan map[string]json.RawMessage,4)
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
   var body map[string]json.RawMessage
   if err:=json.NewDecoder(r.Body).Decode(&body);err!=nil {t.Error(err)}
   requests<-body
   w.Header().Set("Content-Type","application/json")
   io.WriteString(w,"{\"meta\":{\"canonicalID\":\"server-id\"},\"payload\":{\"resource\":{\"settings\":{\"displayName\":\"read name\",\"targetIds\":[\"target-a\",\"target-b\"],\"serverId\":\"read-only-id\"},\"labels\":{\"name\":\"read label\"}}}}")
 }))
 defer server.Close()
 client,err:=papi.NewClient(server.URL)
 if err!=nil {t.Fatal(err)}
 settings:=customfield.NewObjectMust(ctx,&ModelSettings{
   DisplayName:types.StringValue("write name"),
   TargetIDs:customfield.NewListMust[types.String](ctx,[]attr.Value{types.StringValue("target-a"),types.StringValue("target-b")}),
   ServerID:types.StringUnknown(),
 })
 model:=Model{Settings:settings,Label:types.StringValue("write label")}
 response,err:=Create(ctx,client,model,nil)
 if err!=nil {t.Fatal(err)}
 body,err:=io.ReadAll(response.Body)
 response.Body.Close()
 if err!=nil {t.Fatal(err)}
 captured:=<-requests
 if len(captured)!=2 || string(captured["revision"])!="9007199254740993" {t.Fatalf("root mapping or exact numeric constant lost: %#v",captured)}
 var request map[string]json.RawMessage
 if err:=json.Unmarshal(captured["request"],&request);err!=nil {t.Fatal(err)}
 if len(request)!=3 || string(request["mode"])!="\"replace\"" {t.Fatalf("nested constant lost: %#v",request)}
 var configuration map[string]json.RawMessage
 if err:=json.Unmarshal(request["configuration"],&configuration);err!=nil {t.Fatal(err)}
 if len(configuration)!=2 || string(configuration["displayName"])!="\"write name\"" || string(configuration["targetIds"])!="[\"target-a\",\"target-b\"]" {t.Fatalf("nested projection or read-only exclusion failed: %#v",configuration)}
 var labels map[string]string
 if err:=json.Unmarshal(request["labels"],&labels);err!=nil {t.Fatal(err)}
 if len(labels)!=1 || labels["name"]!="write label" {t.Fatalf("deep leaf mapping failed: %#v",labels)}
 decoded,err:=DecodeCreate(body,model)
 if err!=nil {t.Fatal(err)}
 decodedSettings,diags:=decoded.Settings.Value(ctx)
 if diags.HasError() || decodedSettings==nil {t.Fatalf("nested response decode failed: %v",diags)}
 if decoded.ID.ValueString()!="server-id" || decoded.Label.ValueString()!="read label" || decodedSettings.DisplayName.ValueString()!="read name" || decodedSettings.ServerID.ValueString()!="read-only-id" || len(decodedSettings.TargetIDs.Elements())!=2 {t.Fatalf("response/root fields lost: %#v %#v",decoded,decodedSettings)}
 response,err=Create(ctx,client,Model{Settings:settings},nil)
 if err!=nil {t.Fatal(err)}
 response.Body.Close()
 captured=<-requests
 request=map[string]json.RawMessage{}
 if err:=json.Unmarshal(captured["request"],&request);err!=nil {t.Fatal(err)}
 if _,exists:=request["labels"];exists {t.Fatalf("omitted leaf materialized an empty parent: %#v",request)}
}
`)
}

func optionalBindingPresence() *catalog.CompiledPresence {
	return &catalog.CompiledPresence{Omitted: "omit", Null: "reject", Empty: "send"}
}

// Existing SDK operations carry synthetic payloads here to isolate generator
// mappings from the endpoints' backend behavior.
func compileBindingsFixture(t *testing.T, item entry, metadata Metadata, checks string) {
	t.Helper()
	files, err := renderEntry(item, metadata)
	if err != nil {
		t.Fatal(err)
	}
	directory, err := os.MkdirTemp(".", ".bindings-fixture-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(directory) })
	files["bindings_test.go"] = []byte(checks)
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(directory, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	command := exec.Command("go", "test", "-mod=readonly", "-count=1", ".")
	command.Dir = directory
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("generated request/response binding failed: %v\n%s", err, output)
	}
}
