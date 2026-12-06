package catalog

import (
	"context"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestKnownIDReadRejectsPrimitiveViewDespiteValidRootBindings(t *testing.T) {
	definition, err := Parse("catalog.yaml", []byte(`version: 1
data_sources:
  example:
    lookup: {mode: id, attribute: id}
    read:
      operation_id: GetExample
      response:
        status: "200"
        path: [data, name]
        root_fields:
          id: [data, id]
`))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := openapi3.NewLoader().LoadFromData([]byte(basicSpec))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Compile(context.Background(), definition, spec); err == nil || !strings.Contains(err.Error(), "object") {
		t.Fatalf("primitive response view accepted: %v", err)
	}
}

func TestReadViewEmptyPolicyIsExplicit(t *testing.T) {
	for _, policy := range []string{"", "error", "empty", "ignore"} {
		definition, err := Parse("catalog.yaml", []byte(`version: 1
data_sources:
  example:
    lookup: {mode: id, attribute: id}
    read:
      operation_id: GetExample
      response: {status: "200", path: [data]}
`))
		if err != nil {
			t.Fatal(err)
		}
		source := definition.DataSources["example"]
		source.Read.Response.NullView = policy
		definition.DataSources["example"] = source
		spec, err := openapi3.NewLoader().LoadFromData([]byte(basicSpec))
		if err != nil {
			t.Fatal(err)
		}
		compiled, err := Compile(context.Background(), definition, spec)
		if policy == "ignore" {
			if err == nil || !strings.Contains(err.Error(), "null_view") {
				t.Fatalf("unknown empty-view policy accepted: %v", err)
			}
		} else if err != nil || compiled.DataSources[0].Read.Response.NullView != policy {
			t.Fatalf("read policy lost: %v", err)
		}
	}
}
