package tfgen

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
)

func firstSlice(t *testing.T) (*catalog.Catalog, Metadata) {
	t.Helper()
	compiled, err := catalog.CompileFile(context.Background(), "../../terraform.yaml", catalog.Options{})
	if err != nil {
		t.Fatal(err)
	}
	metadata := Metadata{}
	for _, item := range entries(compiled) {
		for _, operation := range item.operations {
			method := "Fixture" + GoName(operation.Role)
			body := false
			var parameters []PathParameter
			for _, input := range operation.Inputs {
				if input.In == "body" {
					body = true
				}
				if input.In == "path" {
					parameters = append(parameters, PathParameter{Name: input.Name, GoName: GoName(input.Name), GoType: "string"})
				}
			}
			metadata[operation.OperationID] = OperationMetadata{OperationID: operation.OperationID, Method: operation.Method, Path: operation.Path, GoMethod: method, HasBody: body, PathParameters: parameters}
		}
	}
	return compiled, metadata
}

func TestGenerationSelectionAndDeterminism(t *testing.T) {
	compiled, metadata := firstSlice(t)
	selection := Selection{Resources: []string{"custom_service"}, DataSources: []string{"user"}}
	first, err := Generate(context.Background(), compiled, metadata, selection)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Generate(context.Background(), compiled, metadata, selection)
	if err != nil || !reflect.DeepEqual(first, second) || len(first) != 8 {
		t.Fatalf("generation is not deterministic: %v", err)
	}
	for path, data := range first {
		if !bytes.HasPrefix(data, []byte(generatedHeader)) || (!strings.Contains(path, "custom_service") && !strings.Contains(path, "user")) {
			t.Fatalf("unexpected output %s", path)
		}
	}
	bindings := string(first[filepath.Join("resources", "custom_service", "bindings.gen.go")])
	for _, expected := range []string{"model.WorkspaceID", `[]string{"teamId"}`, "client.FixtureCreate", "apijson.EncodeInput", "apijson.DecodeValue"} {
		if !strings.Contains(bindings, expected) {
			t.Fatalf("missing %q in generated bindings", expected)
		}
	}
	for _, bad := range []Selection{{Resources: []string{"missing"}}, {Resources: []string{"custom_service", "custom_service"}}} {
		if _, err := Generate(context.Background(), compiled, metadata, bad); err == nil {
			t.Fatalf("accepted invalid selection %#v", bad)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Generate(ctx, compiled, metadata, selection); err != context.Canceled {
		t.Fatalf("cancellation was lost: %v", err)
	}
}

func TestUnsupportedGenerationReturnsNoFiles(t *testing.T) {
	compiled, metadata := firstSlice(t)
	for _, item := range entries(compiled) {
		if item.name != "approval_procedure" {
			continue
		}
		for index := range item.attributes {
			if item.attributes[index].Name == "steps" {
				item.attributes[index].Fields = nil
			}
		}
	}
	files, err := Generate(context.Background(), compiled, metadata, Selection{Resources: []string{"custom_service", "approval_procedure"}})
	if err == nil || files != nil || !strings.Contains(err.Error(), "approval_procedure") {
		t.Fatalf("unsupported generation returned partial files: %v", err)
	}
	capabilities, err := Capabilities(context.Background(), compiled, metadata)
	if err != nil || len(capabilities) != len(compiled.Resources)+len(compiled.DataSources) {
		t.Fatalf("capability report: %d entries, %v", len(capabilities), err)
	}
	for _, capability := range capabilities {
		if capability.Name == "approval_procedure" && capability.Supported {
			t.Fatal("recursive approval procedures reported supported")
		}
	}
}

func TestGeneratedLifecycleAndRegistrationUseCatalogMetadata(t *testing.T) {
	compiled, metadata := firstSlice(t)
	selection := Selection{Resources: []string{"custom_service"}, DataSources: []string{"user"}, PackagePath: "example.test/provider/generated"}
	files, err := Generate(context.Background(), compiled, metadata, selection)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 10 {
		t.Fatalf("expected two lifecycle adapters and registration: %d", len(files))
	}
	resource := string(files[filepath.Join("resources", "custom_service", "resource.gen.go")])
	for _, expected := range []string{"tfruntime.NewResource", "Version: 1", `"team_id": "workspace_id"`, `Mode: "optional_computed"`, "IdentityPath: []string{\"data\", \"id\"}", "GetIdentity:"} {
		if !strings.Contains(resource, expected) {
			t.Fatalf("lifecycle lost catalog metadata %q", expected)
		}
	}
	for path, expected := range map[string]string{
		filepath.Join("resources", "custom_service", "schema.gen.go"): `MarkdownDescription: "The ID of the custom service."`,
		filepath.Join("datasources", "user", "schema.gen.go"):         `MarkdownDescription: "The ID of the object."`,
	} {
		if !strings.Contains(string(files[path]), expected) {
			t.Fatalf("identity documentation missing in %s", path)
		}
	}
	registry := string(files["registry.gen.go"])
	for _, expected := range []string{"example.test/provider/generated/resources/custom_service", "example.test/provider/generated/datasources/user", "func Resources(", "func DataSources("} {
		if !strings.Contains(registry, expected) {
			t.Fatalf("registration lost %q", expected)
		}
	}
	selection.PackagePath = "bad import/path"
	if files, err := Generate(context.Background(), compiled, metadata, selection); err == nil || files != nil {
		t.Fatal("invalid registry import path accepted")
	}
}

func TestGeneratedOperationMetadataMustMatchCatalog(t *testing.T) {
	compiled, metadata := firstSlice(t)
	selection := Selection{DataSources: []string{"user"}}
	operationID := "svrelay.publicv2.PublicAPIServiceV2.GetUser"
	operation := metadata[operationID]
	operation.Path = "/wrong/path"
	metadata[operationID] = operation
	if _, err := Generate(context.Background(), compiled, metadata, selection); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("stale operation metadata was accepted: %v", err)
	}
	delete(metadata, operationID)
	if _, err := Generate(context.Background(), compiled, metadata, selection); err == nil || !strings.Contains(err.Error(), "no generated client metadata") {
		t.Fatalf("missing operation metadata was accepted: %v", err)
	}
}

func TestMetadataUsesStrictStandardJSONDecoder(t *testing.T) {
	operation := OperationMetadata{OperationID: "Get", GoMethod: "ActualSDKName", Path: "/objects/{id}", Method: "GET", PathParameters: []PathParameter{{Name: "id", GoName: "id", GoType: "string"}}}
	document := map[string]any{"version": 1, "operations": []OperationMetadata{operation}}
	raw, _ := json.Marshal(document)
	metadata, err := ReadMetadata(bytes.NewReader(raw))
	if err != nil || metadata["Get"].GoMethod != "ActualSDKName" {
		t.Fatalf("metadata decode: %v", err)
	}
	for _, bad := range []string{`{"version":2}`, `{"version":1,"unknown":true}`, string(raw) + "{}", `{"version":1,"operations":[{"operation_id":"Get","go_method":"broken()"}]}`} {
		if _, err := ReadMetadata(strings.NewReader(bad)); err == nil {
			t.Fatalf("accepted invalid metadata: %s", bad)
		}
	}
	document["operations"] = []OperationMetadata{operation, operation}
	raw, _ = json.Marshal(document)
	if _, err := ReadMetadata(bytes.NewReader(raw)); err == nil {
		t.Fatal("duplicate operation metadata accepted")
	}
}

func TestGeneratedFilesCheckAndOwnership(t *testing.T) {
	output := filepath.Join(t.TempDir(), "generated")
	files := map[string][]byte{"resource/model.gen.go": []byte(generatedHeader + "package resource\n")}
	if err := WriteFiles(output, files, true); err == nil {
		t.Fatal("missing files passed check")
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatal("check created output")
	}
	if err := WriteFiles(output, files, false); err != nil {
		t.Fatal(err)
	}
	if err := WriteFiles(output, files, true); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(output, "resource", "stale.gen.go")
	if err := os.WriteFile(stale, []byte(generatedHeader+"package resource\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteFiles(output, files, true); err == nil {
		t.Fatal("obsolete file passed check")
	}
	if err := WriteFiles(output, files, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("obsolete generated file was not removed")
	}
	handwritten := filepath.Join(output, "notes.go")
	if err := os.WriteFile(handwritten, []byte("package notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteFiles(output, files, false); err == nil || !strings.Contains(err.Error(), "handwritten") {
		t.Fatalf("handwritten file was not protected: %v", err)
	}
	if err := WriteFiles(t.TempDir(), map[string][]byte{"../escape.go": files["resource/model.gen.go"]}, false); err == nil {
		t.Fatal("accepted output outside generated directory")
	}
}

func TestConditionalConstantBindings(t *testing.T) {
	compiled, metadata := firstSlice(t)
	for index := range compiled.Resources {
		resource := &compiled.Resources[index]
		if resource.Name != "custom_service" {
			continue
		}
		for opIndex := range resource.Operations {
			operation := &resource.Operations[opIndex]
			if operation.Role != "update" {
				continue
			}
			operation.Inputs = append(operation.Inputs, catalog.CompiledInput{In: "body", Path: []string{"clearName"}, Constant: json.RawMessage("true"), When: &catalog.InputCondition{Attribute: "name", State: "null"}})
		}
	}
	files, err := Generate(context.Background(), compiled, metadata, Selection{Resources: []string{"custom_service"}})
	if err != nil {
		t.Fatal(err)
	}
	bindings := string(files[filepath.Join("resources", "custom_service", "bindings.gen.go")])
	if !strings.Contains(bindings, `apijson.MatchesInputCondition(ctx, model.Name, "null")`) {
		t.Fatal("conditional constant was not gated")
	}
	lifecycle := string(files[filepath.Join("resources", "custom_service", "resource.gen.go")])
	if !strings.Contains(lifecycle, `Name: "name", Mode: "required", Omitted: "error"`) {
		t.Fatal("conditional clearing changed required-input presence")
	}
}
