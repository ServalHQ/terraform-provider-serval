package tfgen

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
)

func recursiveNodeType(t *testing.T) *catalog.TerraformType {
	t.Helper()
	node := openapi3.NewObjectSchema().WithProperty("name", openapi3.NewStringSchema()).WithProperty("legacy", openapi3.NewBoolSchema())
	node.Properties["next"] = &openapi3.SchemaRef{Ref: "#/components/schemas/Node", Value: node}
	value, err := catalog.ObjectProjection(node)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestExplicitNestedExclusionsGenerateFiniteSchemaAndBindings(t *testing.T) {
	value := recursiveNodeType(t)
	fields := map[string]catalog.CompiledFieldOverride{
		"legacy": {Exclude: true},
		"name":   {Name: "display_name"},
		"next":   {Name: "successor", Fields: map[string]catalog.CompiledFieldOverride{"next": {Exclude: true}, "legacy": {Exclude: true}, "name": {Name: "child_name"}}},
	}
	before, err := json.Marshal(value.Schema)
	if err != nil {
		t.Fatal(err)
	}
	operation := catalog.CompiledOperation{Role: "create", OperationID: "Create", Method: "POST", Path: "/v2/custom-services", RequestBodyRequired: true, Inputs: []catalog.CompiledInput{{In: "body", Path: []string{"node"}, Attribute: "node", Type: value, Presence: optionalBindingPresence()}}, Response: &catalog.CompiledResponse{Status: "200", Path: []string{"data"}, Fields: []catalog.CompiledField{{Attribute: "node", Path: []string{"node"}, Type: value}}}}
	item := entry{name: "fixture", attributes: []catalog.CompiledAttribute{{Name: "node", Mode: "optional", Type: value, Fields: fields}}, operations: []catalog.CompiledOperation{operation}}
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
 "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)
func TestExclusions(t *testing.T){
 ctx:=context.Background()
 schemaDef:=Schema(ctx)
 if diags:=schemaDef.ValidateImplementation(ctx);diags.HasError(){t.Fatal(diags)}
 node:=schemaDef.Attributes["node"].(schema.SingleNestedAttribute)
 child:=node.Attributes["successor"].(schema.SingleNestedAttribute)
 if node.Attributes["legacy"]!=nil||node.Attributes["name"]!=nil||node.Attributes["display_name"]==nil||child.Attributes["legacy"]!=nil||child.Attributes["next"]!=nil||child.Attributes["child_name"]==nil{t.Fatal("wrong configured schema")}
 model,err:=DecodeCreate(json.RawMessage(`+"`"+`{"data":{"node":{"name":"parent","legacy":true,"next":{"name":"child","legacy":true,"next":null}}}}`+"`"+`),Model{})
 if err!=nil{t.Fatal(err)}
 server:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
   body,err:=io.ReadAll(r.Body);if err!=nil{t.Fatal(err)}
   if string(body)!=`+"`"+`{"node":{"name":"parent","next":{"name":"child"}}}`+"`"+`{t.Errorf("excluded field reached API: %s",body)}
   io.WriteString(w,"{}")
 }))
 defer server.Close()
 client,err:=papi.NewClient(server.URL);if err!=nil{t.Fatal(err)}
 response,err:=Create(ctx,client,model,nil);if err!=nil{t.Fatal(err)};response.Body.Close()
}
`)
	after, err := json.Marshal(value.Schema)
	if err != nil || string(before) != string(after) {
		t.Fatal("field selection mutated the API schema")
	}
	item.dataSource = true
	item.attributes[0].Mode = "computed"
	item.operations = nil
	if _, _, err := RenderSchemas(item.name, true, item.attributes, nil); err != nil {
		t.Fatalf("computed data source shape: %v", err)
	}
}

func TestNestedExclusionsDoNotImplicitlyTruncateRecursion(t *testing.T) {
	value := recursiveNodeType(t)
	for _, fields := range []map[string]catalog.CompiledFieldOverride{nil, {"legacy": {Exclude: true}}, {"next": {Fields: map[string]catalog.CompiledFieldOverride{"legacy": {Exclude: true}}}}} {
		if _, _, err := RenderSchemas("fixture", false, []catalog.CompiledAttribute{{Name: "node", Mode: "optional", Type: value, Fields: fields}}, nil); err == nil || !strings.Contains(err.Error(), "recursive") {
			t.Fatalf("unbounded recursion accepted: %v", err)
		}
		if _, err := renderProjection(value, fields); err == nil {
			t.Fatal("unbounded request projection accepted")
		}
		if _, err := renderResponseProjection(value, fields); err == nil {
			t.Fatal("unbounded response projection accepted")
		}
	}
}

func TestNestedExclusionsRejectRequiredAndVariantFields(t *testing.T) {
	for _, variant := range []bool{false, true} {
		object := openapi3.NewObjectSchema().WithProperty("name", openapi3.NewStringSchema()).WithRequired([]string{"name"})
		if variant {
			object = &openapi3.Schema{Type: &openapi3.Types{"object"}, OneOf: openapi3.SchemaRefs{{Value: object}, {Value: openapi3.NewObjectSchema().WithProperty("id", openapi3.NewStringSchema()).WithRequired([]string{"id"})}}}
		}
		value, err := catalog.ObjectProjection(object)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := RenderSchemas("fixture", false, []catalog.CompiledAttribute{{Name: "object", Mode: "optional", Type: value, Fields: map[string]catalog.CompiledFieldOverride{"name": {Exclude: true}}}}, nil); err == nil || !strings.Contains(err.Error(), "cannot be excluded") {
			t.Fatalf("unsafe exclusion accepted: %v", err)
		}
	}
}
