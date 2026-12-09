package tfgen

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
)

func TestPinnedCatalogSupportedArtifactsCompileAndValidate(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles all supported catalog artifacts against the generated SDK")
	}
	ctx := context.Background()
	compiled, err := catalog.CompileFile(ctx, "../../terraform.yaml", catalog.Options{})
	if err != nil {
		t.Fatal(err)
	}
	temporary := t.TempDir()
	program := filepath.Join(temporary, "operations.go")
	command := exec.Command("go", "tool", "oapi-codegen", "-config", "metadata.yaml", "-o", program, "../../spec/openapi.yaml")
	command.Dir = "../../tools/oapi-codegen"
	command.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=readonly")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("generate SDK metadata: %v\n%s", err, output)
	}
	command = exec.Command("go", "run", "-mod=readonly", program)
	command.Dir = "../../tools/oapi-codegen"
	command.Env = append(os.Environ(), "GOWORK=off")
	raw, err := command.Output()
	if err != nil {
		t.Fatalf("run SDK metadata program: %v", err)
	}
	metadata, err := ReadMetadata(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	capabilities, err := Capabilities(ctx, compiled, metadata)
	if err != nil {
		t.Fatal(err)
	}
	selection := Selection{}
	for _, capability := range capabilities {
		if !capability.Supported {
			continue
		}
		if capability.Kind == "resources" {
			selection.Resources = append(selection.Resources, capability.Name)
		} else {
			selection.DataSources = append(selection.DataSources, capability.Name)
		}
	}
	if len(selection.Resources) < 1 || len(selection.DataSources) < 1 {
		t.Fatal("catalog has no supported resource/data-source fixtures")
	}
	files, err := Generate(ctx, compiled, metadata, selection)
	if err != nil {
		t.Fatal(err)
	}
	directory, err := os.MkdirTemp(".", ".catalog-build-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(directory) })
	if err := WriteFiles(directory, files, false); err != nil {
		t.Fatal(err)
	}
	for _, capability := range capabilities {
		if !capability.Supported {
			continue
		}
		source := fmt.Sprintf(`package %s
import (
 "context"
 "testing"
 "reflect"
 "github.com/ServalHQ/terraform-provider-serval/internal/customfield"
)
func TestSchema(t *testing.T) {
 ctx := context.Background()
 if diags := Schema(ctx).ValidateImplementation(ctx); diags.HasError() { t.Fatal(diags) }
 model, diags := customfield.StructToAttributes[Model](ctx)
 if diags.HasError() { t.Fatal(diags) }
 // A custom block value such as Framework timeouts derives child types from schema
 // at decoding time; its zero-value Type cannot reflect those children.
 for name, block := range Schema(ctx).Blocks {
  if reflect.TypeOf(model[name]) != reflect.TypeOf(block.Type()) { t.Fatalf("schema/model block type mismatch: %%s", name) }
  delete(model, name)
 }
 expected := Attributes(ctx)
 if len(model) != len(expected) { t.Fatal("schema/model attribute counts differ") }
 for name, value := range model { if !value.Equal(expected[name]) { t.Fatalf("schema/model type mismatch: %%s", name) } }
}
`, capability.Name)
		if err := os.WriteFile(filepath.Join(directory, capability.Kind, capability.Name, "schema_test.go"), []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	command = exec.Command("go", "test", "-mod=readonly", "./...")
	command.Dir = directory
	command.Env = append(os.Environ(), "GOWORK=off")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("supported catalog artifacts failed compilation/schema validation: %v\n%s", err, output)
	}
	t.Logf("compiled and validated %d resource and %d data-source artifacts", len(selection.Resources), len(selection.DataSources))
}
