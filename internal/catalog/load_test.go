package catalog

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

const loadCatalogFixture = `version: 1
spec: spec.yaml
data_sources:
  thing:
    lookup: {mode: id, attribute: id}
    scope: {kind: organization}
    attributes:
      id: {mode: required}
      name: {mode: computed}
    read:
      operation_id: GetThing
      inputs:
        - in: path
          name: id
          attribute: id
          presence: {omitted: error, "null": reject, empty: reject}
      response:
        status: "200"
        path: [data]
        fields: {id: [id], name: [name]}
`

const loadSpecFixture = `openapi: 3.1.0
info: {title: Loader fixture, version: "1"}
paths:
  /things/{id}:
    get:
      operationId: GetThing
      parameters:
        - name: id
          in: path
          required: true
          schema: {$ref: '#/components/schemas/Identifier'}
      responses:
        "200":
          description: Success
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Envelope'}
components:
  schemas:
    Identifier: {type: string}
    Envelope:
      type: object
      properties:
        data:
          type: object
          properties:
            id: {$ref: '#/components/schemas/Identifier'}
            name: {type: string}
`

func TestParseRejectsDocumentAndKeyAmbiguity(t *testing.T) {
	cases := []struct {
		name string
		data string
		want string
	}{
		{"empty second document", "version: 1\n---\n", "one YAML document"},
		{"sequence root", "- version: 1\n", "must be a YAML mapping"},
		{"unquoted null key", "version: 1\nnull: reject\n", "mapping keys must be strings"},
		{"merge key", "version: 1\nresources:\n  thing:\n    '<<': {}\n", "YAML merge keys are not supported"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			definition, err := Parse("customer-catalog.yaml", []byte(test.data))
			if err == nil {
				t.Fatal("accepted malformed catalog")
			}
			if definition != nil {
				t.Fatal("returned a usable definition after parsing failed")
			}
			for _, want := range []string{"customer-catalog.yaml", test.want} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
		})
	}
}

func TestParseReportsNestedSourceLocation(t *testing.T) {
	_, err := Parse("source.yaml", []byte("version: 1\nresources:\n  thing:\n    attributes: &fields {}\n"))
	var diagnostics Diagnostics
	if !errors.As(err, &diagnostics) || len(diagnostics) != 1 {
		t.Fatalf("expected one located diagnostic, got %v", err)
	}
	location := diagnostics[0].Location
	if location.Filename != "source.yaml" || location.Path != "resources.thing.attributes" || location.Line != 4 || location.Column < 1 {
		t.Fatalf("unexpected source location: %+v", location)
	}
}

func TestCompileFileResolvesInternalReferences(t *testing.T) {
	filename := writeLoadFixture(t, loadCatalogFixture, loadSpecFixture)
	compiled, err := CompileFile(context.Background(), filename, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(compiled.Resources) != 0 || len(compiled.DataSources) != 1 {
		t.Fatalf("unexpected catalog: %+v", compiled)
	}
	read := compiled.DataSources[0].Read
	if read.OperationID != "GetThing" || read.Method != "GET" || read.Path != "/things/{id}" || len(read.Inputs) != 1 || read.Inputs[0].Type.Kind != "string" {
		t.Fatalf("internal parameter reference was not resolved: %+v", read)
	}
	if read.Response == nil || len(read.Response.Fields) != 2 || read.Response.Fields[0].Attribute != "id" || read.Response.Fields[0].Type.Kind != "string" {
		t.Fatalf("internal response references were not resolved: %+v", read.Response)
	}
}

func TestCompileFileReportsCatalogLocation(t *testing.T) {
	definition := strings.Replace(loadCatalogFixture, "operation_id: GetThing", "operation_id: MissingThing", 1)
	filename := writeLoadFixture(t, definition, loadSpecFixture)
	_, err := CompileFile(context.Background(), filename, Options{})
	var diagnostics Diagnostics
	if !errors.As(err, &diagnostics) {
		t.Fatalf("expected catalog diagnostics, got %v", err)
	}
	for _, diagnostic := range diagnostics {
		if diagnostic.Path == "data_sources.thing.read.operation_id" {
			if diagnostic.Filename != filename || diagnostic.Line != 11 || diagnostic.Column < 1 {
				t.Fatalf("incorrect operation source location: %+v", diagnostic)
			}
			return
		}
	}
	t.Fatalf("missing operation diagnostic: %v", err)
}

func TestCompileFileMissingInputs(t *testing.T) {
	t.Run("catalog file", func(t *testing.T) {
		_, err := CompileFile(context.Background(), filepath.Join(t.TempDir(), "absent.yaml"), Options{})
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected missing catalog, got %v", err)
		}
	})
	t.Run("spec path declaration", func(t *testing.T) {
		filename := writeLoadFixture(t, strings.Replace(loadCatalogFixture, "spec: spec.yaml\n", "", 1), loadSpecFixture)
		_, err := CompileFile(context.Background(), filename, Options{})
		if err == nil || !strings.Contains(err.Error(), "spec is required") {
			t.Fatalf("expected missing spec declaration, got %v", err)
		}
	})
	t.Run("spec file", func(t *testing.T) {
		filename := writeLoadFixture(t, loadCatalogFixture, loadSpecFixture)
		if err := os.Remove(filepath.Join(filepath.Dir(filename), "spec.yaml")); err != nil {
			t.Fatal(err)
		}
		_, err := CompileFile(context.Background(), filename, Options{})
		if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), "read OpenAPI snapshot") {
			t.Fatalf("expected missing spec file, got %v", err)
		}
	})
}

func TestCompileFileRejectsExternalReferences(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte("type: string\n"))
	}))
	defer server.Close()

	for _, reference := range []string{"external.yaml", server.URL + "/external.yaml"} {
		t.Run(reference, func(t *testing.T) {
			spec := strings.ReplaceAll(loadSpecFixture, "#/components/schemas/Identifier", reference)
			filename := writeLoadFixture(t, loadCatalogFixture, spec)
			if err := os.WriteFile(filepath.Join(filepath.Dir(filename), "external.yaml"), []byte("this must not be parsed: ["), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := CompileFile(context.Background(), filename, Options{})
			if err == nil || !strings.Contains(err.Error(), "disallowed external ref") {
				t.Fatalf("expected external-reference policy rejection before loading its contents, got %v", err)
			}
		})
	}
	if requests.Load() != 0 {
		t.Fatalf("loader made %d network requests", requests.Load())
	}
}

func writeLoadFixture(t *testing.T, definition, spec string) string {
	t.Helper()
	directory := t.TempDir()
	filename := filepath.Join(directory, "terraform.yaml")
	for name, contents := range map[string]string{filename: definition, filepath.Join(directory, "spec.yaml"): spec} {
		if err := os.WriteFile(name, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return filename
}
