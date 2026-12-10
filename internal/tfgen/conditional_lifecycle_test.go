package tfgen

import (
	"encoding/json"
	"fmt"
	"go/format"
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
)

func TestConditionalLifecyclePreservesExplicitPresence(t *testing.T) {
	for _, tc := range []struct {
		name, omitted, null, want string
	}{
		{"flag_handles_removal", "omit", "reject", "clear"},
		{"explicit_null_send", "omit", "send", "omit"},
		{"explicit_null_clear", "omit", "clear", "omit"},
		{"omission_error", "error", "reject", "error"},
		{"explicit_omission_clear", "clear", "reject", "clear"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := conditionalLifecycleEntry("optional", nil)
			item.operations[0].Inputs = append([]catalog.CompiledInput{{Attribute: "name", Presence: &catalog.CompiledPresence{Omitted: tc.omitted, Null: tc.null}}}, item.operations[0].Inputs...)
			data, err := renderLifecycle(item)
			if err != nil {
				t.Fatal(err)
			}
			data, err = format.Source(data)
			if err != nil {
				t.Fatal(err)
			}
			want := fmt.Sprintf(`Name: "name", Mode: "optional", Omitted: %q, Null: %q, HasDefault: false`, tc.want, tc.null)
			if !strings.Contains(string(data), want) || strings.Count(string(data), `Name: "name"`) != 1 {
				t.Fatalf("conditional flag changed declared wire policy or duplicated field: expected %s\n%s", want, data)
			}
		})
	}
}

func TestConditionalOnlyTriggerCarriesConfigurationPresence(t *testing.T) {
	for _, tc := range []struct {
		name, mode   string
		defaultValue json.RawMessage
	}{
		{"optional", "optional", nil},
		{"optional_computed", "optional_computed", nil},
		{"defaulted_optional_computed", "optional_computed", json.RawMessage(`"default"`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := renderLifecycle(conditionalLifecycleEntry(tc.mode, tc.defaultValue))
			if err != nil {
				t.Fatal(err)
			}
			data, err = format.Source(data)
			if err != nil {
				t.Fatal(err)
			}
			want := fmt.Sprintf(`Name: "name", Mode: %q, Omitted: "clear", Null: "reject", HasDefault: %t`, tc.mode, len(tc.defaultValue) > 0)
			if !strings.Contains(string(data), want) {
				t.Fatalf("condition-only trigger omitted configuration presence metadata: expected %s\n%s", want, data)
			}
		})
	}
}

func conditionalLifecycleEntry(mode string, defaultValue json.RawMessage) entry {
	return entry{name: "fixture", identity: "id", attributes: []catalog.CompiledAttribute{
		{Name: "id", Mode: "computed", Type: schemaTestType("string")},
		{Name: "name", Mode: mode, Default: defaultValue, Type: schemaTestType("string")},
	}, operations: []catalog.CompiledOperation{{Role: "update", Inputs: []catalog.CompiledInput{
		{In: "body", Path: []string{"clearName"}, Constant: json.RawMessage("true"), When: &catalog.InputCondition{Attribute: "name", State: "null"}},
	}}}}
}

func TestConditionalRemovalKeepsDeclaredWireValue(t *testing.T) {
	for _, tc := range []struct {
		null, want string
	}{
		{"send", `{"name":null,"clearName":true}`},
		{"clear", `{"name":"","clearName":true}`},
		{"reject", `{"clearName":true}`},
	} {
		t.Run(tc.null, func(t *testing.T) {
			text := schemaTestType("string")
			text.Schema.Nullable = true
			pathInput := catalog.CompiledInput{In: "path", Name: "id", Attribute: "id", Type: text, Presence: &catalog.CompiledPresence{Omitted: "error", Null: "reject", Empty: "reject"}}
			response := &catalog.CompiledResponse{Status: "200", Path: []string{"data"}, Type: &catalog.TerraformType{Kind: "object"}, Fields: []catalog.CompiledField{
				{Attribute: "id", Path: []string{"id"}, Type: text},
				{Attribute: "name", Path: []string{"name"}, Type: text},
			}}
			item := conditionalLifecycleEntry("optional", nil)
			item.operations[0].OperationID = "Update"
			item.operations[0].Method = "PATCH"
			item.operations[0].Path = "/v2/custom-services/{id}"
			item.operations[0].Response = response
			item.operations[0].Inputs = append([]catalog.CompiledInput{pathInput, {In: "body", Path: []string{"name"}, Attribute: "name", Type: text, Presence: &catalog.CompiledPresence{Omitted: "omit", Null: tc.null, Empty: "send", ClearValue: json.RawMessage(`""`)}}}, item.operations[0].Inputs...)
			item.operations = append(item.operations, catalog.CompiledOperation{Role: "read", OperationID: "Read", Method: "GET", Path: "/v2/custom-services/{id}", Inputs: []catalog.CompiledInput{pathInput}, Response: response})
			metadata := Metadata{
				"Update": {OperationID: "Update", Method: "PATCH", Path: "/v2/custom-services/{id}", GoMethod: "SvrelayPublicv2PublicAPIServiceV2UpdateCustomServiceWithBody", HasBody: true, PathParameters: []PathParameter{{Name: "id", GoName: "Id", GoType: "string"}}},
				"Read":   {OperationID: "Read", Method: "GET", Path: "/v2/custom-services/{id}", GoMethod: "SvrelayPublicv2PublicAPIServiceV2GetCustomService", PathParameters: []PathParameter{{Name: "id", GoName: "Id", GoType: "string"}}},
			}
			compileBindingsFixture(t, item, metadata, fmt.Sprintf(`package fixture
import (
 "context"
 "encoding/json"
 "io"
 "net/http"
 "net/http/httptest"
 "reflect"
 "testing"
 "github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
 "github.com/ServalHQ/terraform-provider-serval/internal/tfruntime"
 "github.com/hashicorp/terraform-plugin-framework/resource"
 "github.com/hashicorp/terraform-plugin-framework/tfsdk"
 "github.com/hashicorp/terraform-plugin-framework/types"
)
func TestRemovedOptionalField(t *testing.T) {
 ctx:=context.Background()
 var body map[string]any
 writes:=0
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if r.Method!="GET" {writes++;if err:=json.NewDecoder(r.Body).Decode(&body);err!=nil {t.Error(err)}}
  w.Header().Set("Content-Type","application/json")
  io.WriteString(w,"{\"data\":{\"id\":\"existing\",\"name\":null}}")
 }))
 defer server.Close()
 client,err:=papi.NewClient(server.URL)
 if err!=nil {t.Fatal(err)}
 holder:=&tfruntime.ClientHolder{}
 holder.Set(client)
 r:=NewResource(holder)
 state:=func(model Model) tfsdk.State {
  result:=tfsdk.State{Schema:Schema(ctx)}
  if d:=result.Set(ctx,&model);d.HasError(){t.Fatal(d)}
  return result
 }
 prior:=state(Model{ID:types.StringValue("existing"),Name:types.StringValue("old")})
 planned:=state(Model{ID:types.StringValue("existing"),Name:types.StringNull()})
 configured:=state(Model{ID:types.StringNull(),Name:types.StringNull()})
 response:=resource.UpdateResponse{}
 r.Update(ctx,resource.UpdateRequest{State:prior,Plan:tfsdk.Plan{Schema:planned.Schema,Raw:planned.Raw},Config:tfsdk.Config{Schema:configured.Schema,Raw:configured.Raw}},&response)
 if response.Diagnostics.HasError(){t.Fatal(response.Diagnostics)}
 var want map[string]any
 if err:=json.Unmarshal([]byte(%q),&want);err!=nil{t.Fatal(err)}
 if writes!=1 || !reflect.DeepEqual(body,want){t.Fatalf("wrong removed-field request: writes=%%d body=%%#v want=%%#v",writes,body,want)}
}
`, tc.want))
		})
	}
}
