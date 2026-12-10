package catalog

import (
	"context"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestCompoundImportScope(t *testing.T) {
	for _, test := range []struct {
		name    string
		imports []string
		mutate  func(*Definition)
		want    string
	}{
		{name: "scoped", imports: []string{"name", "id"}},
		{name: "missing canonical", imports: []string{"name"}, want: "canonical identity"},
		{name: "duplicate", imports: []string{"name", "id", "id"}, want: "duplicate import"},
		{name: "unknown", imports: []string{"name", "missing", "id"}, want: "unknown import"},
		{name: "missing scope", imports: []string{"id"}, want: "unavailable during import"},
		{name: "mutable scope", imports: []string{"name", "id"}, mutate: func(d *Definition) { d.Resources["example"].Attributes["name"] = Attribute{Mode: "required"} }, want: "must be required and require replacement"},
		{name: "optional scope", imports: []string{"name", "id"}, mutate: func(d *Definition) {
			d.Resources["example"].Attributes["name"] = Attribute{Mode: "optional", RequiresReplace: true}
		}, want: "must be required and require replacement"},
	} {
		t.Run(test.name, func(t *testing.T) {
			d, s := fixture(t)
			r := d.Resources["example"]
			r.Identity.Import = test.imports
			r.Operations.Read.Inputs = append(r.Operations.Read.Inputs, Input{In: "query", Name: "scope", Attribute: "name", Presence: &Presence{Omitted: "error", Null: "reject", Empty: "reject"}})
			d.Resources["example"] = r
			s.Paths.Value("/examples/{id}").Get.Parameters = openapi3.Parameters{{Value: &openapi3.Parameter{Name: "scope", In: "query", Required: true, Schema: openapi3.NewSchemaRef("", openapi3.NewStringSchema())}}}
			if test.mutate != nil {
				test.mutate(d)
			}
			_, err := Compile(context.Background(), d, s)
			if test.want == "" && err != nil {
				t.Fatal(err)
			}
			if test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Fatalf("wanted %q, got %v", test.want, err)
			}
		})
	}
}
