package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
)

func TestRunArgumentErrors(t *testing.T) {
	for _, args := range [][]string{
		nil,
		{"generate"},
		{"validate", "--unknown"},
		{"validate", "extra.yaml"},
		{"validate", "--catalog"},
		{"inspect", "--json=false"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(context.Background(), args, &stdout, &stderr); code != 2 {
				t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
			}
			if stdout.Len() != 0 || stderr.Len() == 0 {
				t.Fatalf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
			}
		})
	}
}

func TestRunHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), []string{"validate", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "-catalog") || stdout.Len() != 0 {
		t.Fatalf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
	}
}

func TestRunMissingCatalog(t *testing.T) {
	var stdout, stderr bytes.Buffer
	missing := filepath.Join(t.TempDir(), "missing.yaml")
	if code := run(context.Background(), []string{"validate", "-catalog", missing}, &stdout, &stderr); code != 1 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if stdout.Len() != 0 || !strings.Contains(stderr.String(), "missing.yaml") {
		t.Fatalf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
	}
}

func TestRunPinnedCatalog(t *testing.T) {
	filename := filepath.Join("..", "..", "terraform.yaml")
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	definition, err := catalog.Parse(filename, data)
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), []string{"validate", "-catalog", filename}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
	if stdout.String() != "Catalog is valid.\n" || stderr.Len() != 0 {
		t.Fatalf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
	}
	var previous string
	for range 2 {
		stdout.Reset()
		stderr.Reset()
		if code := run(context.Background(), []string{"inspect", "--json", "-catalog", filename}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
		}
		var result map[string]json.RawMessage
		if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
			t.Fatalf("inspect emitted invalid JSON: %v", err)
		}
		if len(result) == 0 || stderr.Len() != 0 {
			t.Fatalf("result = %v, stderr = %s", result, stderr.String())
		}
		var resources, dataSources []json.RawMessage
		if err := json.Unmarshal(result["resources"], &resources); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(result["data_sources"], &dataSources); err != nil {
			t.Fatal(err)
		}
		if len(resources) != len(definition.Resources) || len(dataSources) != len(definition.DataSources) {
			t.Fatalf("compiled %d resources and %d data sources", len(resources), len(dataSources))
		}
		if previous != "" && previous != stdout.String() {
			t.Fatal("inspect output changed with identical inputs")
		}
		previous = stdout.String()
	}
}

func TestRunRejectedMappingProducesNoOutput(t *testing.T) {
	contents, err := os.ReadFile(filepath.Join("..", "..", "terraform.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := filepath.Abs(filepath.Join("..", "..", "spec", "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	invalid := strings.Replace(string(contents), "CreateCustomService", "NonexistentCustomService", 1)
	filename := filepath.Join(t.TempDir(), "invalid.yaml")
	if err := os.WriteFile(filename, []byte(invalid), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"inspect", "-catalog", filename, "-spec", spec}, &stdout, &stderr)
	if code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "NonexistentCustomService") || !strings.Contains(stderr.String(), "custom_service") {
		t.Fatalf("exit = %d, stdout = %q, stderr = %s", code, stdout.String(), stderr.String())
	}
}

func TestRunRelocatedCheckout(t *testing.T) {
	root := filepath.Join("..", "..")
	relocated := t.TempDir()
	if err := os.Mkdir(filepath.Join(relocated, "spec"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"terraform.yaml", filepath.Join("spec", "openapi.yaml")} {
		contents, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(relocated, path), contents, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var outputs []string
	for _, directory := range []string{root, relocated} {
		var stdout, stderr bytes.Buffer
		code := run(context.Background(), []string{"inspect", "-catalog", filepath.Join(directory, "terraform.yaml")}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
		}
		outputs = append(outputs, stdout.String())
	}
	if outputs[0] != outputs[1] {
		t.Fatal("resolved catalog depends on checkout location")
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("output unavailable") }

func TestRunOutputFailure(t *testing.T) {
	for _, command := range []string{"validate", "inspect"} {
		t.Run(command, func(t *testing.T) {
			var stderr bytes.Buffer
			code := run(context.Background(), []string{command, "-catalog", filepath.Join("..", "..", "terraform.yaml")}, failingWriter{}, &stderr)
			if code != 1 || !strings.Contains(stderr.String(), "output unavailable") {
				t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
			}
		})
	}
}

func TestRunSpecOverride(t *testing.T) {
	var stderr bytes.Buffer
	code := run(context.Background(), []string{
		"validate", "-catalog", filepath.Join("..", "..", "terraform.yaml"),
		"-spec", filepath.Join(t.TempDir(), "missing-spec.yaml"),
	}, io.Discard, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "missing-spec.yaml") {
		t.Fatalf("exit = %d, stderr = %s", code, stderr.String())
	}
}
