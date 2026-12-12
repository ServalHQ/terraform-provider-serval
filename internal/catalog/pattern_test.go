package catalog

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestStringPatternValidation(t *testing.T) {
	for _, tc := range []struct {
		name, pattern, mode, kind string
		fallback                  json.RawMessage
		invalid                   bool
	}{
		{"valid", "^[a-z]+$", "optional_computed", "string", json.RawMessage(`"valid"`), false},
		{"invalid_regex", "[", "optional", "string", nil, true},
		{"wrong_type", "^a$", "optional", "integer", nil, true},
		{"computed", "^a$", "computed", "string", nil, true},
		{"default", "^a$", "optional_computed", "string", json.RawMessage(`"b"`), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := compiler{definition: &Definition{}}
			c.fieldRules("fields.name", Attribute{Pattern: tc.pattern, Mode: tc.mode}, &TerraformType{Kind: tc.kind}, tc.fallback)
			if (len(c.errors) > 0) != tc.invalid {
				t.Fatalf("pattern validation: %+v", c.errors)
			}
		})
	}
	d, s := inferenceFixture(t)
	a := d.Resources["example"].Attributes["name"]
	a.Pattern = "^[a-z]+$"
	d.Resources["example"].Attributes["name"] = a
	compiled, err := Compile(context.Background(), d, s)
	if err != nil {
		t.Fatal(err)
	}
	if inferredAttribute(t, compiled.Resources[0], "name").Pattern != a.Pattern {
		t.Fatal("compiled pattern lost")
	}
	d, s = responseAlignmentFixture(t)
	a = d.Resources["example"].Attributes["rows"]
	a.Fields["offset"] = Attribute{Mode: "required", Pattern: "."}
	d.Resources["example"].Attributes["rows"] = a
	if _, err := Compile(context.Background(), d, s); err == nil || !strings.Contains(err.Error(), "pattern applies only to top-level") {
		t.Fatalf("nested pattern silently ignored: %v", err)
	}
}
