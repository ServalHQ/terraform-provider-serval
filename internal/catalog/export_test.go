package catalog

import (
	"context"
	"strings"
	"testing"
)

func TestExportFieldMetadataValidation(t *testing.T) {
	for _, tc := range []struct {
		name       string
		field      string
		definition Attribute
		want       string
	}{
		{"reference", "name", Attribute{Reference: &Reference{ResourceTypes: []string{"example"}, Parent: true}}, ""},
		{"computed reference", "id", Attribute{Reference: &Reference{ResourceTypes: []string{"example"}}}, ""},
		{"unknown target", "name", Attribute{Reference: &Reference{ResourceTypes: []string{"missing"}}}, "unknown or duplicate"},
		{"duplicate target", "name", Attribute{Reference: &Reference{ResourceTypes: []string{"example", "example"}}}, "unknown or duplicate"},
		{"empty targets", "name", Attribute{Reference: &Reference{}}, "at least one target"},
		{"artifact", "name", Attribute{Artifact: &Artifact{PathPattern: "content/{slug}.txt"}}, ""},
		{"computed artifact", "id", Attribute{Artifact: &Artifact{PathPattern: "content/{slug}.txt"}}, "configurable non-sensitive"},
		{"sensitive artifact", "name", Attribute{Sensitive: true, Artifact: &Artifact{PathPattern: "content/{slug}.txt"}}, "configurable non-sensitive"},
		{"escaping artifact", "name", Attribute{Artifact: &Artifact{PathPattern: "../{slug}.txt"}}, "clean relative path"},
		{"absolute artifact", "name", Attribute{Artifact: &Artifact{PathPattern: "/{slug}.txt"}}, "clean relative path"},
		{"unknown placeholder", "name", Attribute{Artifact: &Artifact{PathPattern: "{kind}/{slug}.txt"}}, "clean relative path"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			definition, spec := fixture(t)
			field := definition.Resources["example"].Attributes[tc.field]
			field.Reference, field.Artifact, field.Sensitive = tc.definition.Reference, tc.definition.Artifact, tc.definition.Sensitive
			definition.Resources["example"].Attributes[tc.field] = field
			_, err := Compile(context.Background(), definition, spec)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}

func TestNestedReferenceMetadata(t *testing.T) {
	definition, spec := nestedFieldFixture(t)
	fields := definition.Resources["example"].Attributes["method"].Fields["linked"].Fields
	field := fields["roleIds"]
	field.Reference = &Reference{ResourceTypes: []string{"example"}}
	fields["roleIds"] = field
	compiled, err := Compile(context.Background(), definition, spec)
	if err != nil {
		t.Fatal(err)
	}
	ref := inferredAttribute(t, compiled.Resources[0], "method").Fields["linked"].Fields["roleIds"].Reference
	if ref == nil || ref.ResourceTypes[0] != "example" {
		t.Fatal("nested reference was lost")
	}
	field.Reference.Parent = true
	fields["roleIds"] = field
	if _, err = Compile(context.Background(), definition, spec); err == nil || !strings.Contains(err.Error(), "single scalar target") {
		t.Fatalf("accepted collection parent: %v", err)
	}
}

func TestArtifactBoundary(t *testing.T) {
	t.Run("nested", func(t *testing.T) {
		definition, spec := nestedFieldFixture(t)
		fields := definition.Resources["example"].Attributes["method"].Fields["linked"].Fields
		field := fields["roleIds"]
		field.Artifact = &Artifact{PathPattern: "content/{slug}.txt"}
		fields["roleIds"] = field
		if _, err := Compile(context.Background(), definition, spec); err == nil || !strings.Contains(err.Error(), "only top-level artifact") {
			t.Fatalf("accepted nested artifact: %v", err)
		}
	})
	t.Run("multiple", func(t *testing.T) {
		definition, spec := fixture(t)
		for _, name := range []string{"id", "name"} {
			field := definition.Resources["example"].Attributes[name]
			field.Artifact = &Artifact{PathPattern: "content/{slug}.txt"}
			definition.Resources["example"].Attributes[name] = field
		}
		if _, err := Compile(context.Background(), definition, spec); err == nil || !strings.Contains(err.Error(), "only one top-level artifact") {
			t.Fatalf("accepted multiple artifacts: %v", err)
		}
	})
}
