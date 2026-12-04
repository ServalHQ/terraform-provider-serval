package metadata

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/oapi-codegen/oapi-codegen/v2/pkg/codegen"
	"go.yaml.in/yaml/v4"
)

type manifest struct {
	Version    int         `json:"version"`
	Operations []operation `json:"operations"`
}

type operation struct {
	OperationID    string          `json:"operation_id"`
	Method         string          `json:"method"`
	Path           string          `json:"path"`
	GoMethod       string          `json:"go_method"`
	HasBody        bool            `json:"has_body"`
	ParamsType     string          `json:"params_type"`
	PathParameters []pathParameter `json:"path_parameters"`
	Parameters     []parameter     `json:"parameters"`
}

type pathParameter struct {
	Name   string `json:"name"`
	GoName string `json:"go_name"`
	GoType string `json:"go_type"`
}

type parameter struct {
	In       string `json:"in"`
	Name     string `json:"name"`
	GoName   string `json:"go_name"`
	GoType   string `json:"go_type"`
	Required bool   `json:"required"`
}

func TestConfigurationParity(t *testing.T) {
	metadata := loadConfig(t, "metadata.yaml")
	client := loadConfig(t, "papi.yaml")
	if !metadata.Generate.Client || metadata.Generate.Models {
		t.Fatal("metadata must run the client pass without emitting models")
	}
	metadata.PackageName = client.PackageName
	metadata.Generate = client.Generate
	metadata.OutputOptions.UserTemplates = client.OutputOptions.UserTemplates
	if !reflect.DeepEqual(metadata, client) {
		t.Fatal("metadata and client configurations must use identical overlays, naming and nullable settings")
	}
}

func TestPinnedOperations(t *testing.T) {
	spec := filepath.Join(repoDir(t), "spec", "openapi.yaml")
	output := generateManifest(t, filepath.Join(toolDir(t), "metadata.yaml"), spec)
	doc, err := openapi3.NewLoader().LoadFromFile(spec)
	if err != nil {
		t.Fatal(err)
	}
	byID := indexManifest(t, output)
	count := 0
	for path, item := range doc.Paths.Map() {
		for method, specOperation := range item.Operations() {
			count++
			op, ok := byID[specOperation.OperationID]
			if !ok {
				t.Errorf("missing operation %s", specOperation.OperationID)
				continue
			}
			if op.Method != method || op.Path != path || op.HasBody != (specOperation.RequestBody != nil) {
				t.Errorf("operation %s does not match its spec method/path/body", op.OperationID)
			}
			expected := map[string]*openapi3.Parameter{}
			for _, group := range []openapi3.Parameters{item.Parameters, specOperation.Parameters} {
				for _, ref := range group {
					expected[ref.Value.In+":"+ref.Value.Name] = ref.Value
				}
			}
			if len(op.PathParameters)+len(op.Parameters) != len(expected) {
				t.Errorf("operation %s lost parameters: got %d, want %d", op.OperationID, len(op.PathParameters)+len(op.Parameters), len(expected))
			}
			seen := map[string]bool{}
			for _, p := range op.PathParameters {
				key := "path:" + p.Name
				if expected[key] == nil || p.GoName == "" || p.GoType == "" || seen[key] {
					t.Errorf("invalid path parameter metadata on %s: %+v", op.OperationID, p)
				}
				seen[key] = true
			}
			for _, p := range op.Parameters {
				key := p.In + ":" + p.Name
				want := expected[key]
				if want == nil || p.GoName == "" || p.GoType == "" || seen[key] || (want != nil && p.Required != want.Required) {
					t.Errorf("invalid parameter metadata on %s: %+v", op.OperationID, p)
				}
				seen[key] = true
			}
			if (op.ParamsType != "") != (len(op.Parameters) > 0) {
				t.Errorf("operation %s params type and fields disagree", op.OperationID)
			}
		}
	}
	if len(byID) != count {
		t.Errorf("got %d operations, want all %d operations", len(byID), count)
	}
	const prefix = "svrelay.publicv2.PublicAPIServiceV2."
	for id, want := range map[string]string{
		"CreateCustomService": "SvrelayPublicv2PublicAPIServiceV2CreateCustomServiceWithBody",
		"GetCustomService":    "SvrelayPublicv2PublicAPIServiceV2GetCustomService",
		"DeleteCustomService": "SvrelayPublicv2PublicAPIServiceV2DeleteCustomService",
	} {
		if got := byID[prefix+id].GoMethod; got != want {
			t.Errorf("%s Go method = %q, want %q", id, got, want)
		}
	}
	if !bytes.Equal(output, generateManifest(t, filepath.Join(toolDir(t), "metadata.yaml"), spec)) {
		t.Fatal("metadata generation is not deterministic")
	}
	client, err := os.ReadFile(filepath.Join(repoDir(t), "internal", "apiclient", "papi", "client.gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	clientPath := filepath.Join(t.TempDir(), "client.go")
	if err := os.WriteFile(clientPath, client, 0600); err != nil {
		t.Fatal(err)
	}
	compileBindings(t, byID, clientPath, "papi")
}

func TestSyntheticMetadataCompilesAgainstSDK(t *testing.T) {
	dir := t.TempDir()
	spec := filepath.Join(toolDir(t), "metadata", "testdata", "parameters.yaml")
	metadataConfig := loadConfig(t, "metadata.yaml")
	metadataConfig.OutputOptions.Overlay = codegen.OutputOptionsOverlay{}
	metadataConfig.OutputOptions.NameNormalizer = string(codegen.NameNormalizerFunctionToCamelCaseWithInitialisms)
	for name, path := range metadataConfig.OutputOptions.UserTemplates {
		metadataConfig.OutputOptions.UserTemplates[name] = filepath.Join(toolDir(t), path)
	}
	configPath := writeConfig(t, dir, "metadata.yaml", metadataConfig)
	ops := indexManifest(t, generateManifest(t, configPath, spec))
	get := ops["read.http.id"]
	if get.GoMethod != "ReadHTTPID" {
		t.Fatalf("configured normalizer not reflected: %q", get.GoMethod)
	}
	if got := get.PathParameters; len(got) != 2 || got[0].Name != "type" || got[0].GoName != "pType" || got[0].GoType != "int64" || got[1].Name != "id" {
		t.Fatalf("path order, keyword escaping, or types lost: %+v", got)
	}
	if len(get.Parameters) != 5 {
		t.Fatalf("parameter metadata lost: %+v", get.Parameters)
	}
	for _, p := range get.Parameters {
		if p.Name == "optionalFilter" && p.GoType != "*string" {
			t.Errorf("nullable optional parameter type = %q", p.GoType)
		}
		if p.Name == "X-Trace" && p.GoName != "TraceToken" {
			t.Errorf("explicit x-go-name ignored: %q", p.GoName)
		}
	}
	if got := ops["write.http.id\"雪"].GoMethod; !strings.HasSuffix(got, "WithBody") {
		t.Fatalf("raw operation ID quoting or body method selection lost: %q", got)
	}

	clientConfig := metadataConfig
	clientConfig.Generate.Models = true
	clientConfig.OutputOptions.UserTemplates = nil
	clientPath := filepath.Join(dir, "client.go")
	run(t, toolDir(t), "go", "tool", "oapi-codegen", "-config", writeConfig(t, dir, "client.yaml", clientConfig), "-o", clientPath, spec)
	compileBindings(t, ops, clientPath, "main")
}

func compileBindings(t *testing.T, ops map[string]operation, clientPath, packageName string) {
	t.Helper()
	var proof strings.Builder
	fmt.Fprintf(&proof, "package %s\n", packageName)
	proof.WriteString("import (\"context\"; \"io\"; \"testing\"; \"time\"; \"github.com/oapi-codegen/nullable\"; openapi_types \"github.com/oapi-codegen/runtime/types\")\n")
	proof.WriteString("var _ nullable.Nullable[string]\nvar _ io.Reader\nvar _ time.Time\nvar _ openapi_types.UUID\n")
	i := 0
	for _, op := range ops {
		fmt.Fprintf(&proof, "func check%d(client *Client) {\n", i)
		i++
		args := []string{"context.Background()"}
		for n, p := range op.PathParameters {
			fmt.Fprintf(&proof, "var path%d %s\n", n, p.GoType)
			args = append(args, fmt.Sprintf("path%d", n))
		}
		if op.ParamsType != "" {
			fmt.Fprintf(&proof, "var params %s\n", op.ParamsType)
			args = append(args, "&params")
			for _, p := range op.Parameters {
				fmt.Fprintf(&proof, "{ var field %s; field = params.%s; params.%s = field }\n", p.GoType, p.GoName, p.GoName)
			}
		}
		if op.HasBody {
			args = append(args, `"application/json"`, "io.Reader(nil)")
		}
		fmt.Fprintf(&proof, "_, _ = client.%s(%s)\n}\n", op.GoMethod, strings.Join(args, ", "))
	}
	proof.WriteString("func TestMetadataBindingsCompile(t *testing.T) {}\n")
	proofPath := filepath.Join(filepath.Dir(clientPath), "bindings_test.go")
	if err := os.WriteFile(proofPath, []byte(proof.String()), 0600); err != nil {
		t.Fatal(err)
	}
	run(t, repoDir(t), "go", "test", clientPath, proofPath)
}

func toolDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func repoDir(t *testing.T) string {
	t.Helper()
	return filepath.Clean(filepath.Join(toolDir(t), "..", ".."))
}

func loadConfig(t *testing.T, name string) codegen.Configuration {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(toolDir(t), name))
	if err != nil {
		t.Fatal(err)
	}
	var config codegen.Configuration
	if err := yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	return config
}

func writeConfig(t *testing.T, dir, name string, config codegen.Configuration) string {
	t.Helper()
	data, err := yaml.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func generateManifest(t *testing.T, config, spec string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "operations.go")
	run(t, toolDir(t), "go", "tool", "oapi-codegen", "-config", config, "-o", path, spec)
	return run(t, toolDir(t), "go", "run", path)
}

func indexManifest(t *testing.T, data []byte) map[string]operation {
	t.Helper()
	var manifest manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatalf("invalid manifest: %v", err)
	}
	if manifest.Version != 1 || len(manifest.Operations) == 0 {
		t.Fatalf("invalid manifest version/count: %d/%d", manifest.Version, len(manifest.Operations))
	}
	byID := map[string]operation{}
	for _, op := range manifest.Operations {
		if op.OperationID == "" || op.GoMethod == "" || op.PathParameters == nil || op.Parameters == nil {
			t.Fatalf("incomplete metadata: %+v", op)
		}
		if _, exists := byID[op.OperationID]; exists {
			t.Fatalf("duplicate operation %s", op.OperationID)
		}
		byID[op.OperationID] = op
	}
	return byID
}

func run(t *testing.T, dir, executable string, args ...string) []byte {
	t.Helper()
	cmd := exec.Command(executable, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=readonly")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s %s: %v\n%s\n%s", executable, strings.Join(args, " "), err, stderr.String(), stdout.String())
	}
	return stdout.Bytes()
}
