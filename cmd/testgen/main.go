package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/ServalHQ/terraform-provider-serval/pkg/export"
)

func main() {
	outDir := "test-workspace"
	if len(os.Args) > 1 {
		outDir = os.Args[1]
	}

	raw, err := os.ReadFile(filepath.Join("internal", "directgen", "testdata", "resources.json"))
	if err != nil {
		log.Fatal(err)
	}
	var fixtures map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fixtures); err != nil {
		log.Fatal(err)
	}
	var input []export.Resource
	for _, kind := range export.SupportedResourceTypes() {
		fixture, ok := fixtures[strings.TrimPrefix(kind, "serval_")]
		if !ok {
			log.Fatalf("missing fixture for %s", kind)
		}
		input = append(input, export.Resource{Type: kind, Name: "exported", RawJSON: fixture})
	}

	opts := export.GenerateOptions{
		ProviderAddress:  "registry.opentofu.org/servalhq/serval",
		TerraformVersion: "1.9.0",
		Lineage:          "testgen-e2e",
	}

	result, err := export.Generate(input, opts)
	if err != nil {
		log.Fatalf("Generate failed: %v", err)
	}

	if err := os.MkdirAll(outDir, 0755); err != nil {
		log.Fatalf("mkdir %s: %v", outDir, err)
	}

	statePath := filepath.Join(outDir, "terraform.tfstate")
	prettyState, _ := json.MarshalIndent(json.RawMessage(result.StateJSON), "", "  ")
	if err := os.WriteFile(statePath, append(prettyState, '\n'), 0644); err != nil {
		log.Fatalf("write state: %v", err)
	}
	fmt.Printf("Wrote %s (%d bytes, %d resources)\n", statePath, len(prettyState), len(input))

	providerBlock := `terraform {
  required_providers {
    serval = {
      source = "servalhq/serval"
    }
  }
}

provider "serval" {}

`
	hclPath := filepath.Join(outDir, "main.tf")
	hcl := providerBlock + result.HCL
	if err := os.WriteFile(hclPath, []byte(hcl), 0644); err != nil {
		log.Fatalf("write HCL: %v", err)
	}
	fmt.Printf("Wrote %s (%d bytes)\n", hclPath, len(hcl))

	fmt.Println("\nDirect generation complete. Supported types exercised:")
	for _, r := range input {
		fmt.Printf("  %s.%s\n", r.Type, r.Name)
	}
}
