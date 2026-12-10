package catalog

import (
	"context"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestPreserveNoopComputedOptIn(t *testing.T) {
	d, s := inferenceFixture(t)
	r := d.Resources["example"]
	r.PreserveNoopComputed = true
	d.Resources["example"] = r
	compiled, err := Compile(context.Background(), d, s)
	if err != nil {
		t.Fatal(err)
	}
	if !compiled.Resources[0].PreserveNoopComputed {
		t.Fatal("catalog lost plan opt-in")
	}
	s.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value.Required = nil
	r.Attributes["name"] = Attribute{Mode: "optional_computed", RequiresReplace: true}
	r.Operations.Create.Inputs = []Input{{In: "body", Path: []string{"name"}, Attribute: "name", Presence: &Presence{Omitted: "clear", Null: "reject", Empty: "send", ClearValue: yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "default"}}}}
	d.Resources["example"] = r
	if _, err = Compile(context.Background(), d, s); err == nil || !strings.Contains(err.Error(), "cannot clear an omitted optional_computed") {
		t.Fatalf("unsafe omission clear accepted: %v", err)
	}
}
