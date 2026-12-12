package catalog

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

const lookupCatalog = `version: 1
spec: spec.yaml
data_sources:
  example_lookup:
    lookup:
      mode: id
      attribute: id
      required: [parent_id, external_id]
      scope: [parent_id]
      selectors: {parent_id: [parentId], external_id: [externalId], kind: [kind]}
      wait: true
    pagination: {request_in: body, request_token: pageToken, request_page_size: pageSize, page_size: 100, response_token: [nextPageToken], item_identity: [id]}
    fields:
      id: {mode: optional_computed}
      parentId: {mode: optional_computed}
      externalId: {mode: optional_computed}
      kind: {mode: optional_computed}
    read:
      operation_id: GetExample
      response: {status: "200", path: [data], root_fields: {owners: [owners]}}
    resolve:
      operation_id: SearchExamples
      read_only: true
      inputs:
        - {in: body, path: [parentIds], attribute: parent_id, singleton: true}
        - {in: body, path: [externalIds], attribute: external_id, singleton: true}
      response: {status: "200", path: [data], items: true}
`

const lookupSpec = `openapi: 3.1.0
info: {title: Lookup fixture, version: "1"}
paths:
  /examples/{id}:
    get:
      operationId: GetExample
      parameters:
        - {in: path, name: id, required: true, schema: {type: string}}
      responses:
        "200":
          description: success
          content:
            application/json:
              schema:
                type: object
                properties:
                  owners: {type: array, items: {type: string}}
                  data:
                    type: object
                    properties:
                      id: {type: string}
                      parentId: {type: string}
                      externalId: {type: [string, 'null']}
                      kind: {type: string}
                      count: {type: integer}
  /examples/search:
    post:
      operationId: SearchExamples
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              properties:
                parentIds: {type: array, items: {type: string}}
                externalIds: {type: array, items: {type: string}}
                pageToken: {type: string}
                pageSize: {type: integer, format: int32, maximum: 100}
      responses:
        "200":
          description: success
          content:
            application/json:
              schema:
                type: object
                properties:
                  data:
                    type: array
                    items:
                      type: object
                      properties:
                        id: {type: string}
                        parentId: {type: string}
                        externalId: {type: [string, 'null']}
                        kind: {type: string}
                        count: {type: integer}
                  nextPageToken: {type: string}
`

func compileLookup(t *testing.T, mutate func(*DataSource, *openapi3.T)) (*Catalog, error) {
	t.Helper()
	definition, err := Parse("lookup.yaml", []byte(lookupCatalog))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := openapi3.NewLoader().LoadFromData([]byte(lookupSpec))
	if err != nil {
		t.Fatal(err)
	}
	source := definition.DataSources["example_lookup"]
	if mutate != nil {
		mutate(&source, spec)
	}
	definition.DataSources["example_lookup"] = source
	return Compile(context.Background(), definition, spec)
}

func TestCompileSelectorLookupProjectsItemAndScalarInputs(t *testing.T) {
	compiled, err := compileLookup(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	source := compiled.DataSources[0]
	if source.Read.Method != "GET" || !source.Resolve.ReadOnly || !source.Resolve.Response.Items || source.Resolve.Response.Type.Kind != "object" || source.Lookup.Mode != "id" {
		t.Fatalf("incorrect read: %+v", source.Read)
	}
	if len(source.Attributes) != 6 {
		t.Fatalf("unexpected attributes: %+v", source.Attributes)
	}
	for _, attr := range source.Attributes {
		if slices.Contains([]string{"parent_id", "external_id", "kind"}, attr.Name) && attr.Type.Kind != "string" {
			t.Fatalf("selector must be scalar: %+v", attr)
		}
		if attr.Name == "data" || attr.Name == "next_page_token" {
			t.Fatalf("envelope exposed: %+v", attr)
		}
	}
	for _, input := range source.Resolve.Inputs {
		if input.Singleton && input.Type.Kind != "string" {
			t.Fatalf("singleton wasn't projected: %+v", input)
		}
	}
}

func TestCompileSelectorLookupRejectsInvalidMetadata(t *testing.T) {
	tests := []struct {
		name, want string
		mutate     func(*DataSource, *openapi3.T)
	}{
		{"unmarked POST", "cannot use HTTP POST", func(s *DataSource, _ *openapi3.T) { s.Resolve.ReadOnly = false }},
		{"write verb", "read_only is only valid", func(s *DataSource, spec *openapi3.T) {
			p := spec.Paths.Value("/examples/search")
			p.Put, p.Post = p.Post, nil
		}},
		{"identity required", "computed string", func(s *DataSource, _ *openapi3.T) { s.Attributes["id"] = Attribute{Mode: "required"} }},
		{"identity wrong path", "identity must map", func(s *DataSource, _ *openapi3.T) { s.Pagination.ItemIdentity = []string{"parentId"} }},
		{"identity number", "item identity must be a string", func(s *DataSource, _ *openapi3.T) {
			s.Lookup.Attribute = "count"
			s.Pagination.ItemIdentity = []string{"count"}
		}},
		{"selectors absent", "require exact-match", func(s *DataSource, _ *openapi3.T) { s.Lookup.Selectors = nil }},
		{"selector unknown", "optional_computed string", func(s *DataSource, _ *openapi3.T) { s.Lookup.Selectors["unknown"] = []string{"kind"} }},
		{"selector computed", "optional_computed string", func(s *DataSource, _ *openapi3.T) { s.Lookup.Selectors["id"] = []string{"id"} }},
		{"selector missing path", "explicit item string path", func(s *DataSource, _ *openapi3.T) { s.Lookup.Selectors["kind"] = nil }},
		{"selector wrong type", "must have string type", func(s *DataSource, _ *openapi3.T) { s.Lookup.Selectors["kind"] = []string{"count"} }},
		{"selector duplicate path", "duplicates", func(s *DataSource, _ *openapi3.T) { s.Lookup.Selectors["kind"] = []string{"parentId"} }},
		{"scope absent", "scope selectors", func(s *DataSource, _ *openapi3.T) { s.Lookup.Scope = nil }},
		{"scope optional", "required selector", func(s *DataSource, _ *openapi3.T) { s.Lookup.Scope = []string{"kind"} }},
		{"scope unbound", "must bind", func(s *DataSource, _ *openapi3.T) {
			s.Lookup.Scope = []string{"kind"}
			s.Lookup.Required = append(s.Lookup.Required, "kind")
		}},
		{"scope duplicate", "duplicate scope", func(s *DataSource, _ *openapi3.T) { s.Lookup.Scope = []string{"parent_id", "parent_id"} }},
		{"missing selector", "must be an exact-match", func(s *DataSource, _ *openapi3.T) { delete(s.Lookup.Selectors, "kind") }},
		{"pagination absent", "explicit collection pagination", func(s *DataSource, _ *openapi3.T) { s.Pagination = nil }},
		{"pagination location", "request_in must be", func(s *DataSource, _ *openapi3.T) { s.Pagination.RequestIn = "header" }},
		{"pagination conflict", "overlaps", func(s *DataSource, _ *openapi3.T) { s.Pagination.RequestToken = "externalIds" }},
		{"pagination wrong token", "cursor must be a string", func(s *DataSource, _ *openapi3.T) { s.Pagination.RequestToken = "pageSize" }},
		{"pagination wrong size", "constant does not match", func(s *DataSource, _ *openapi3.T) { s.Pagination.RequestPageSize = "pageToken" }},
		{"page bound", "maximum", func(s *DataSource, _ *openapi3.T) { s.Pagination.PageSize = 101 }},
		{"response token wrong type", "response cursor must be a string", func(s *DataSource, _ *openapi3.T) { s.Pagination.ResponseToken = []string{"data"} }},
		{"items attribute", "instead of an items attribute", func(s *DataSource, _ *openapi3.T) { s.Pagination.ItemsAttribute = "items" }},
		{"not an item response", "item response", func(s *DataSource, _ *openapi3.T) { s.Resolve.Response.Items = false }},
		{"item path scalar", "array of objects", func(s *DataSource, _ *openapi3.T) { s.Resolve.Response.Path = []string{"nextPageToken"} }},
		{"item null view", "cannot use null_view", func(s *DataSource, _ *openapi3.T) { s.Resolve.Response.NullView = "empty" }},
		{"item root fields", "cannot use null_view", func(s *DataSource, _ *openapi3.T) {
			s.Resolve.Response.RootFields = map[string][]string{"id": {"nextPageToken"}}
		}},
		{"singleton read-only array", "cannot write a read-only API field", func(s *DataSource, spec *openapi3.T) {
			spec.Paths.Value("/examples/search").Post.RequestBody.Value.Content.Get("application/json").Schema.Value.Properties["parentIds"].Value.ReadOnly = true
		}},
		{"singleton minimum items", "permits exactly one item", func(s *DataSource, spec *openapi3.T) {
			spec.Paths.Value("/examples/search").Post.RequestBody.Value.Content.Get("application/json").Schema.Value.Properties["parentIds"].Value.MinItems = 2
		}},
		{"singleton maximum items", "permits exactly one item", func(s *DataSource, spec *openapi3.T) {
			zero := uint64(0)
			spec.Paths.Value("/examples/search").Post.RequestBody.Value.Content.Get("application/json").Schema.Value.Properties["parentIds"].Value.MaxItems = &zero
		}},
		{"singleton scalar", "singleton requires", func(s *DataSource, _ *openapi3.T) { s.Resolve.Inputs[0].Path = []string{"pageToken"} }},
		{"singleton constant", "singleton requires", func(s *DataSource, _ *openapi3.T) {
			s.Resolve.Inputs[0].Attribute = ""
			s.Resolve.Inputs[0].Constant = literal(t, []string{"id"})
		}},
		{"singleton mismatch", "incompatible", func(s *DataSource, _ *openapi3.T) { s.Resolve.Inputs[0].Singleton = false }},
		{"old single mode", "mode must be", func(s *DataSource, _ *openapi3.T) { s.Lookup.Mode = "single" }},
		{"required absent", "required selector group", func(s *DataSource, _ *openapi3.T) { s.Lookup.Required = nil }},
		{"required unknown", "required must name", func(s *DataSource, _ *openapi3.T) { s.Lookup.Required = []string{"unknown"} }},
		{"required duplicate", "duplicate required", func(s *DataSource, _ *openapi3.T) { s.Lookup.Required = []string{"parent_id", "parent_id"} }},
		{"selector missing GET output", "final GET response", func(s *DataSource, spec *openapi3.T) {
			delete(spec.Paths.Value("/examples/{id}").Get.Responses.Value("200").Value.Content.Get("application/json").Schema.Value.Properties["data"].Value.Properties, "kind")
		}},
		{"no resolver", "requires a resolve operation", func(s *DataSource, _ *openapi3.T) { s.Resolve = nil }},
		{"wait wrong mode", "requires id lookup mode", func(s *DataSource, _ *openapi3.T) { s.Lookup.Mode = "list" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := compileLookup(t, tt.mutate)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("want %q, got %v", tt.want, err)
			}
		})
	}
}

func TestReadOnlyDeclarationRejectsMutationLifecycle(t *testing.T) {
	definition, spec := fixture(t)
	definition.Resources["example"].Operations.Create.ReadOnly = true
	_, err := Compile(context.Background(), definition, spec)
	if err == nil || !strings.Contains(err.Error(), "read_only is only valid on POST read operations") {
		t.Fatalf("mutation read_only declaration accepted: %v", err)
	}
}
