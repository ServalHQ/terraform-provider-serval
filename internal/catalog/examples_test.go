package catalog

import (
	"context"
	"strings"
	"testing"
)

func TestExampleValuesUseTerraformNamesAndRejectComputedFields(t *testing.T) {
	for _, test := range []struct {
		values string
		valid  bool
	}{
		{`{id: "known-object"}`, true},
		{`{name: "response-only"}`, false},
		{`{missing: "unknown"}`, false},
	} {
		t.Run(test.values, func(t *testing.T) {
			definition := strings.Replace(loadCatalogFixture, "    lookup:", "    example: {values: "+test.values+"}\n    lookup:", 1)
			filename := writeLoadFixture(t, definition, loadSpecFixture)
			compiled, err := CompileFile(context.Background(), filename, Options{})
			if test.valid {
				if err != nil || string(compiled.DataSources[0].Example.Values["id"]) != `"known-object"` {
					t.Fatalf("example was not preserved: %v, %v", compiled, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "example.values.") || !strings.Contains(err.Error(), "configurable Terraform attribute") {
				t.Fatalf("expected located example diagnostic, got %v", err)
			}
		})
	}
}
