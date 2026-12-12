package catalog

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"gopkg.in/yaml.v3"
)

func responseAlignmentFixture(t *testing.T) (*Definition, *openapi3.T) {
	t.Helper()
	d, s := inferenceFixture(t)
	write := openapi3.NewObjectSchema().WithProperty("externalId", openapi3.NewStringSchema()).WithProperty("offset", openapi3.NewIntegerSchema())
	write.Required = []string{"externalId", "offset"}
	read := openapi3.NewObjectSchema().WithProperty("externalId", openapi3.NewStringSchema()).WithProperty("offset", openapi3.NewIntegerSchema()).WithProperty("serverId", openapi3.NewStringSchema())
	s.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value.Properties["rows"] = openapi3.NewSchemaRef("", openapi3.NewArraySchema().WithItems(write))
	s.Components.Schemas["Envelope"].Value.Properties["data"].Value.Properties["rows"] = openapi3.NewSchemaRef("", openapi3.NewArraySchema().WithItems(read))
	d.Resources["example"].Attributes["rows"] = Attribute{Mode: "optional_computed", RequiresReplace: true, AlignBy: []string{"external_key", "offset"}, Fields: map[string]Attribute{"externalId": {Name: "external_key", Mode: "required"}, "offset": {Mode: "required"}}}
	return d, s
}

func TestResponseAlignmentRejectsAmbiguousPartialTuple(t *testing.T) {
	d, s := responseAlignmentFixture(t)
	r := d.Resources["example"]
	r.Example.Values = map[string]yaml.Node{"rows": literal(t, []map[string]any{
		{"external_key": "a", "offset": 0},
		{"external_key": "a", "offset": 60},
	})}
	// The API may return exactly those rows in reverse order. A tuple containing
	// only external_key cannot preserve the distinct configured offsets.
	s.Components.Schemas["Envelope"].Value.Properties["data"].Value.Properties["rows"].Value.Example = []map[string]any{
		{"externalId": "a", "offset": 60},
		{"externalId": "a", "offset": 0},
	}
	a := r.Attributes["rows"]
	a.AlignBy = []string{"external_key"}
	r.Attributes["rows"] = a
	d.Resources["example"] = r
	if _, err := Compile(context.Background(), d, s); err == nil || !strings.Contains(err.Error(), `missing "offset"`) {
		t.Fatalf("ambiguous tuple must fail catalog compilation: %v", err)
	}
	a.AlignBy = []string{"external_key", "offset"}
	r.Attributes["rows"] = a
	d.Resources["example"] = r
	if _, err := Compile(context.Background(), d, s); err != nil {
		t.Fatalf("complete configurable tuple rejected: %v", err)
	}
}

func TestResponseAlignmentRequiresCreateFieldOrExplicitOverride(t *testing.T) {
	for _, explicitRequired := range []bool{false, true} {
		t.Run(map[bool]string{false: "update_only_required", true: "explicit_required"}[explicitRequired], func(t *testing.T) {
			d, s := responseAlignmentFixture(t)
			create := s.Paths.Value("/examples").Post
			createRow := create.RequestBody.Value.Content["application/json"].Schema.Value.Properties["rows"].Value.Items.Value
			createRow.Required = []string{"externalId"}
			updateRow := openapi3.NewObjectSchema().WithProperty("externalId", openapi3.NewStringSchema()).WithProperty("offset", openapi3.NewIntegerSchema())
			updateRow.Required = []string{"externalId", "offset"}
			body := openapi3.NewObjectSchema().WithProperty("rows", openapi3.NewArraySchema().WithItems(updateRow))
			s.Paths.Value("/examples/{id}").Patch = &openapi3.Operation{
				OperationID: "UpdateExample", Responses: create.Responses,
				RequestBody: &openapi3.RequestBodyRef{Value: &openapi3.RequestBody{Required: true, Content: openapi3.NewContentWithJSONSchema(body)}},
			}
			r := d.Resources["example"]
			r.Operations.Update = &Operation{OperationID: "UpdateExample", Response: &Response{Status: "200", Path: []string{"data"}}}
			a := r.Attributes["rows"]
			a.Fields["offset"] = Attribute{}
			if explicitRequired {
				a.Fields["offset"] = Attribute{Mode: "required"}
			}
			r.Attributes["rows"] = a
			d.Resources["example"] = r
			_, err := Compile(context.Background(), d, s)
			if explicitRequired {
				if err != nil {
					t.Fatalf("explicit required override rejected: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), `alignment key "offset" must be a required writable field`) {
				t.Fatalf("update-only requiredness accepted: %v", err)
			}
		})
	}
}

func TestResponseAlignmentUsesEffectiveWriteSchema(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		t.Run(map[bool]string{false: "required_create_allOf", true: "read_only_allOf"}[readOnly], func(t *testing.T) {
			d, s := responseAlignmentFixture(t)
			rows := s.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value.Properties["rows"].Value
			write := rows.Items.Value
			a := d.Resources["example"].Attributes["rows"]
			a.Fields["offset"] = Attribute{}
			if readOnly {
				inner := openapi3.NewIntegerSchema()
				inner.ReadOnly = true
				write.Properties["offset"] = openapi3.NewSchemaRef("", &openapi3.Schema{AllOf: openapi3.SchemaRefs{openapi3.NewSchemaRef("", inner)}})
			} else {
				rows.Items = openapi3.NewSchemaRef("", &openapi3.Schema{AllOf: openapi3.SchemaRefs{openapi3.NewSchemaRef("", write)}})
			}
			d.Resources["example"].Attributes["rows"] = a
			_, err := Compile(context.Background(), d, s)
			if readOnly {
				if err == nil || !strings.Contains(err.Error(), `alignment key "offset" must be a required writable field`) {
					t.Fatalf("composed read-only write field accepted: %v", err)
				}
			} else if err != nil {
				t.Fatalf("composed create requirement ignored: %v", err)
			}
		})
	}
}

func TestResponseAlignmentCatalogValidation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		change  func(*Definition, *openapi3.T)
		invalid bool
	}{
		{"renamed_scalar_tuple", func(*Definition, *openapi3.T) {}, false},
		{"empty", func(d *Definition, _ *openapi3.T) {
			a := d.Resources["example"].Attributes["rows"]
			a.AlignBy = []string{}
			d.Resources["example"].Attributes["rows"] = a
		}, true},
		{"duplicate", func(d *Definition, _ *openapi3.T) {
			a := d.Resources["example"].Attributes["rows"]
			a.AlignBy = []string{"offset", "offset"}
			d.Resources["example"].Attributes["rows"] = a
		}, true},
		{"api_name", func(d *Definition, _ *openapi3.T) {
			a := d.Resources["example"].Attributes["rows"]
			a.AlignBy = []string{"externalId"}
			d.Resources["example"].Attributes["rows"] = a
		}, true},
		{"missing", func(d *Definition, _ *openapi3.T) {
			a := d.Resources["example"].Attributes["rows"]
			a.AlignBy = []string{"missing"}
			d.Resources["example"].Attributes["rows"] = a
		}, true},
		{"read_only_key", func(d *Definition, _ *openapi3.T) {
			a := d.Resources["example"].Attributes["rows"]
			a.AlignBy = []string{"server_id"}
			d.Resources["example"].Attributes["rows"] = a
		}, true},
		{"optional_key", func(d *Definition, _ *openapi3.T) {
			a := d.Resources["example"].Attributes["rows"]
			a.Fields["offset"] = Attribute{Mode: "optional"}
			d.Resources["example"].Attributes["rows"] = a
		}, true},
		{"set", func(d *Definition, _ *openapi3.T) {
			a := d.Resources["example"].Attributes["rows"]
			a.Collection = "set"
			d.Resources["example"].Attributes["rows"] = a
		}, true},
		{"computed_parent", func(d *Definition, _ *openapi3.T) {
			a := d.Resources["example"].Attributes["rows"]
			a.Mode = "computed"
			d.Resources["example"].Attributes["rows"] = a
		}, true},
		{"excluded", func(d *Definition, _ *openapi3.T) {
			d.Resources["example"].Attributes["rows"] = Attribute{Exclude: true, AlignBy: []string{"offset"}}
		}, true},
		{"nested", func(d *Definition, _ *openapi3.T) {
			a := d.Resources["example"].Attributes["rows"]
			a.Fields["offset"] = Attribute{Mode: "required", AlignBy: []string{"offset"}}
			d.Resources["example"].Attributes["rows"] = a
		}, true},
		{"structured_key", func(d *Definition, s *openapi3.T) {
			for _, rows := range []*openapi3.Schema{s.Paths.Value("/examples").Post.RequestBody.Value.Content["application/json"].Schema.Value.Properties["rows"].Value, s.Components.Schemas["Envelope"].Value.Properties["data"].Value.Properties["rows"].Value} {
				rows.Items.Value.Properties["offset"] = openapi3.NewSchemaRef("", openapi3.NewArraySchema().WithItems(openapi3.NewIntegerSchema()))
			}
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, s := responseAlignmentFixture(t)
			tc.change(d, s)
			compiled, err := Compile(context.Background(), d, s)
			if tc.invalid {
				if err == nil || !strings.Contains(err.Error(), "align") && !strings.Contains(err.Error(), "excluded") {
					t.Fatalf("invalid alignment accepted: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := inferredAttribute(t, compiled.Resources[0], "rows")
			if got.Collection != "list" || !slices.Equal(got.AlignBy, []string{"external_key", "offset"}) {
				t.Fatalf("alignment metadata lost: %+v", got)
			}
		})
	}
}

func TestResponseAlignmentParsesYAML(t *testing.T) {
	d, err := Parse("alignment.yaml", []byte(strings.Replace(inferredCatalog, "name: {requires_replace: true}", "name: {requires_replace: true, align_by: [name]}", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(d.Resources["example"].Attributes["name"].AlignBy, []string{"name"}) {
		t.Fatal("align_by metadata was not parsed")
	}
}
