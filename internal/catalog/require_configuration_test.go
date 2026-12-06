package catalog

import (
	"context"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestNestedRequireConfiguration(t *testing.T) {
	definition, spec := nestedFieldFixture(t)
	definition.Resources["example"].Attributes["method"].Fields["linked"] = Attribute{Fields: map[string]Attribute{
		"roleIds": {Name: "target_ids", Collection: "set", Mode: "optional_computed", RequireConfiguration: true},
	}}
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	field := inferredAttribute(t, compiled.Resources[0], "method").Fields["linked"].Fields["roleIds"]
	if !field.RequireConfiguration || len(field.Default) != 0 || field.Mode != "optional_computed" || field.Name != "target_ids" {
		t.Fatalf("explicit configuration contract lost: %+v", field)
	}
}

func TestRejectInvalidRequireConfiguration(t *testing.T) {
	for _, test := range []struct {
		name  string
		field Attribute
		root  bool
		want  string
	}{
		{"missing mode", Attribute{RequireConfiguration: true}, false, "requires optional_computed mode without a default"},
		{"required", Attribute{Mode: "required", RequireConfiguration: true}, false, "requires optional_computed mode without a default"},
		{"optional", Attribute{Mode: "optional", RequireConfiguration: true}, false, "requires optional_computed mode without a default"},
		{"computed", Attribute{Mode: "computed", RequireConfiguration: true}, false, "requires optional_computed mode without a default"},
		{"default", Attribute{Mode: "optional_computed", RequireConfiguration: true, Default: yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}}, false, "requires optional_computed mode without a default"},
		{"excluded", Attribute{Exclude: true, RequireConfiguration: true}, false, "excluded nested fields cannot have other settings"},
		{"top level", Attribute{Mode: "optional_computed", RequireConfiguration: true, RequiresReplace: true}, true, "applies only to nested fields"},
		{"top level excluded", Attribute{Exclude: true, RequireConfiguration: true}, true, "excluded fields cannot declare Terraform behavior"},
	} {
		t.Run(test.name, func(t *testing.T) {
			definition, spec := nestedFieldFixture(t)
			if test.root {
				definition.Resources["example"].Attributes["method"] = test.field
			} else {
				definition.Resources["example"].Attributes["method"].Fields["linked"] = Attribute{Fields: map[string]Attribute{"roleIds": test.field}}
			}
			if _, err := Compile(context.Background(), definition, spec); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected %q, got %v", test.want, err)
			}
		})
	}
}
