package tfexamples

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	providerimpl "github.com/ServalHQ/terraform-provider-serval/internal"
	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/zclconf/go-cty/cty"
)

func TestCatalogExamplesPassActualProviderValidation(t *testing.T) {
	ctx := context.Background()
	compiled, err := catalog.CompileFile(ctx, "../../terraform.yaml", catalog.Options{})
	if err != nil {
		t.Fatal(err)
	}
	server := providerserver.NewProtocol6(providerimpl.NewProvider("test")())()
	files, err := Generate(ctx, compiled, server)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2*len(compiled.Resources)+len(compiled.DataSources) {
		t.Fatalf("unexpected example/import file count: %d", len(files))
	}
	for filename, contents := range files {
		if strings.HasSuffix(filename, ".tf") {
			if _, diagnostics := hclsyntax.ParseConfig(contents, filename, hcl.InitialPos); diagnostics.HasErrors() {
				t.Fatalf("%s: %s", filename, diagnostics.Error())
			}
		}
	}
	again, err := Generate(ctx, compiled, server)
	if err != nil || !reflect.DeepEqual(files, again) {
		t.Fatalf("example generation is not deterministic: %v", err)
	}
	for index := range compiled.Resources {
		item := &compiled.Resources[index]
		for _, name := range item.Identity.ImportOptional {
			item.Example.Values[name] = json.RawMessage("null")
		}
	}
	defaulted, err := Generate(ctx, compiled, server)
	if err != nil {
		t.Fatal(err)
	}
	for name, contents := range defaulted {
		if strings.HasSuffix(name, "import.sh") && strings.Contains(string(contents), "/null") {
			t.Fatalf("null configuration must use the import default, not an invalid segment: %s", contents)
		}
	}
}

func TestCompoundImportExampleUsesScopeAndEscapesSegments(t *testing.T) {
	got, err := importExample([]string{"workspace_id", "id"}, map[string]json.RawMessage{"workspace_id": json.RawMessage(`"workspace/one"`)})
	if err != nil || got != "workspace%2Fone/"+exampleID {
		t.Fatalf("import example: %q, %v", got, err)
	}
	for _, value := range []string{`""`, `12`, `null`} {
		if _, err := importExample([]string{"workspace_id", "id"}, map[string]json.RawMessage{"workspace_id": json.RawMessage(value)}); err == nil {
			t.Fatalf("invalid scope example %s", value)
		}
	}
}

func TestNestedExamplesRespectProviderConfigurability(t *testing.T) {
	attributes := []*tfprotov6.SchemaAttribute{{Name: "settings", Optional: true, NestedType: &tfprotov6.SchemaObject{Nesting: tfprotov6.SchemaObjectNestingModeSingle, Attributes: []*tfprotov6.SchemaAttribute{
		{Name: "required_child", Required: true, Type: tftypes.String},
		{Name: "computed_child", Computed: true, Type: tftypes.String},
		{Name: "optional_child", Optional: true, Type: tftypes.String},
	}}}}
	values, err := object(attributes, nil, map[string]json.RawMessage{"settings": json.RawMessage(`{}`)})
	if err != nil || string(values["settings"]) != `{"required_child":"example"}` {
		t.Fatalf("required child not inferred: %s, %v", values["settings"], err)
	}
	for _, invalid := range []string{`{"computed_child":"value"}`, `{"unknown":"value"}`} {
		if _, err := object(attributes, nil, map[string]json.RawMessage{"settings": json.RawMessage(invalid)}); err == nil {
			t.Fatalf("accepted invalid nested example %s", invalid)
		}
	}
}

func TestSamplesUseMetadataWithoutOverridingExplicitValues(t *testing.T) {
	attribute := &tfprotov6.SchemaAttribute{Name: "choice", Required: true, Type: tftypes.String}
	field := catalog.CompiledAttribute{Name: "choice", Type: &catalog.TerraformType{Kind: "string", Schema: &openapi3.Schema{Example: "from-api"}}}
	value, err := sample(attribute, field)
	if err != nil || string(value) != `"from-api"` {
		t.Fatalf("API example not used: %s, %v", value, err)
	}
	field.AllowedValues = []string{"allowed"}
	value, err = sample(attribute, field)
	if err != nil || string(value) != `"allowed"` {
		t.Fatalf("Terraform constraint not preferred: %s, %v", value, err)
	}
	values, err := object([]*tfprotov6.SchemaAttribute{attribute}, []catalog.CompiledAttribute{field}, map[string]json.RawMessage{"choice": json.RawMessage(`"literal ${not_a_reference}"`)})
	if err != nil || string(values["choice"]) != `"literal ${not_a_reference}"` {
		t.Fatalf("explicit example not retained: %v, %v", values, err)
	}
}

func TestMultilineExamplePreservesLiteralContent(t *testing.T) {
	for _, original := range []string{"first\n  indented\n", "EOT\n${literal}\n%{literal}\n", "first\nno trailing newline"} {
		tokens, err := valueTokens(cty.StringVal(original))
		if err != nil {
			t.Fatal(err)
		}
		expression, diagnostics := hclsyntax.ParseExpression(append(tokens.Bytes(), '\n'), "example.tf", hcl.InitialPos)
		if diagnostics.HasErrors() {
			t.Fatal(diagnostics.Error())
		}
		value, diagnostics := expression.Value(nil)
		if diagnostics.HasErrors() || value.AsString() != original {
			t.Fatalf("literal changed: %q, %s", value.AsString(), diagnostics.Error())
		}
	}
}
