package catalog

import (
	"context"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

const listCatalog = `version: 1
spec: spec.yaml
data_sources:
  examples:
    lookup: {mode: list}
    pagination:
      request_token: pageToken
      request_page_size: pageSize
      page_size: 1000
      response_token: [nextPageToken]
      items_attribute: items
      item_identity: [id]
    fields:
      data:
        name: items
        fields:
          teamId: {name: workspace_id}
      nextPageToken: {exclude: true}
      teamId: {name: workspace_id, mode: optional}
      parentId: {mode: optional}
    constraints:
      - at_least_one_of: [workspace_id, parent_id]
    read:
      operation_id: ListExamples
      inputs:
        - {in: query, name: teamId, attribute: workspace_id}
        - {in: query, name: parentId, attribute: parent_id}
      response: {status: "200"}
`

const listSpec = `openapi: 3.1.0
info: {title: List fixture, version: "1"}
paths:
  /examples:
    get:
      operationId: ListExamples
      parameters:
        - {in: query, name: pageToken, schema: {type: string}}
        - {in: query, name: pageSize, schema: {type: integer, format: int32, maximum: 2000}}
        - {in: query, name: teamId, schema: {type: string}}
        - {in: query, name: parentId, schema: {type: string}}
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
                        name: {type: string}
                        teamId: {type: string}
                  nextPageToken: {type: [string, 'null']}
`

func compileList(t *testing.T, input string, mutate func(*Definition)) (*Catalog, error) {
	t.Helper()
	definition, err := Parse("list.yaml", []byte(input))
	if err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		mutate(definition)
	}
	spec, err := openapi3.NewLoader().LoadFromData([]byte(listSpec))
	if err != nil {
		t.Fatal(err)
	}
	return Compile(context.Background(), definition, spec)
}

func TestCompileListInfersCollectionAndOptionalFilters(t *testing.T) {
	compiled, err := compileList(t, listCatalog, func(d *Definition) {
		source := d.DataSources["examples"]
		source.Read.Inputs = nil
		d.DataSources["examples"] = source
	})
	if err != nil {
		t.Fatal(err)
	}
	source := compiled.DataSources[0]
	if len(source.Attributes) != 3 || len(source.Read.Inputs) != 4 || source.Pagination == nil || len(source.Constraints) != 1 {
		t.Fatalf("unexpected compiled list: %+v", source)
	}
	for _, field := range source.Attributes {
		if field.Name == "items" {
			if field.Mode != "computed" || field.Type.Kind != "array" || field.Type.Items.Kind != "object" || field.Fields["teamId"].Name != "workspace_id" {
				t.Fatalf("item schema/overrides lost: %+v", field)
			}
		} else if field.Mode != "optional" || field.Type.Kind != "string" {
			t.Fatalf("filter should remain optional: %+v", field)
		}
	}
}

func TestCompileListRejectsInvalidPaginationAndConstraints(t *testing.T) {
	for _, test := range []struct{ name, old, replacement, message string }{
		{"cursor missing", "request_token: pageToken", "request_token: absent", "parameter query:absent does not exist"},
		{"cursor type", "request_token: pageToken", "request_token: pageSize", "pagination"},
		{"page size bound", "page_size: 1000", "page_size: 3000", "maximum"},
		{"page size zero", "page_size: 1000", "page_size: 0", "positive page size"},
		{"response cursor", "response_token: [nextPageToken]", "response_token: [absent]", "response_token"},
		{"response cursor type", "response_token: [nextPageToken]", "response_token: [data]", "response cursor must be a string"},
		{"page metadata", "nextPageToken: {exclude: true}", "nextPageToken: {}", "exclude page-level metadata"},
		{"items missing", "items_attribute: items", "items_attribute: unknown", "unknown items attribute"},
		{"items scalar", "items_attribute: items", "items_attribute: workspace_id", "computed list attribute"},
		{"identity absent", "item_identity: [id]", "item_identity: [absent]", "item_identity"},
		{"identity empty", "item_identity: [id]", "item_identity: []", "explicit string identity"},
		{"constraint computed", "[workspace_id, parent_id]", "[workspace_id, items]", "computed-only field"},
		{"duplicate constraint", "[workspace_id, parent_id]", "[workspace_id, workspace_id]", "duplicate field"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := compileList(t, strings.Replace(listCatalog, test.old, test.replacement, 1), nil)
			if err == nil || !strings.Contains(err.Error(), test.message) {
				t.Fatalf("want %q, got %v", test.message, err)
			}
		})
	}
	_, err := compileList(t, listCatalog, func(d *Definition) {
		source := d.DataSources["examples"]
		source.Pagination = nil
		d.DataSources["examples"] = source
	})
	if err == nil || !strings.Contains(err.Error(), "require explicit collection pagination") {
		t.Fatalf("missing pagination: %v", err)
	}
}

func TestCompileSinglePageList(t *testing.T) {
	input := strings.Replace(listCatalog, "    pagination:\n      request_token: pageToken\n      request_page_size: pageSize\n      page_size: 1000\n      response_token: [nextPageToken]", "    pagination:\n      mode: single_page", 1)
	input = strings.Replace(input, "      nextPageToken: {exclude: true}\n", "", 1)
	specText := strings.ReplaceAll(listSpec, "        - {in: query, name: pageToken, schema: {type: string}}\n", "")
	specText = strings.ReplaceAll(specText, "        - {in: query, name: pageSize, schema: {type: integer, format: int32, maximum: 2000}}\n", "")
	specText = strings.ReplaceAll(specText, "                  nextPageToken: {type: [string, 'null']}\n", "")
	for _, test := range []struct{ name, setting, want string }{
		{"complete collection", "", ""},
		{"request cursor", "      request_token: pageToken\n", "cannot declare cursor"},
		{"response cursor", "      response_token: [nextPageToken]\n", "cannot declare cursor"},
		{"page size", "      page_size: 100\n", "cannot declare cursor"},
		{"request location", "      request_in: body\n", "cannot declare cursor"},
	} {
		t.Run(test.name, func(t *testing.T) {
			definition, err := Parse("single.yaml", []byte(strings.Replace(input, "      mode: single_page\n", "      mode: single_page\n"+test.setting, 1)))
			if err != nil {
				t.Fatal(err)
			}
			source := definition.DataSources["examples"]
			source.Read.Inputs = nil // Query filters must still be inferred.
			definition.DataSources["examples"] = source
			spec, err := openapi3.NewLoader().LoadFromData([]byte(specText))
			if err != nil {
				t.Fatal(err)
			}
			compiled, err := Compile(context.Background(), definition, spec)
			if test.want != "" {
				if err == nil || !strings.Contains(err.Error(), test.want) {
					t.Fatalf("want %q, got %v", test.want, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := compiled.DataSources[0]; got.Pagination.Mode != "single_page" || len(got.Read.Inputs) != 2 || len(got.Attributes) != 3 {
				t.Fatalf("single-page list lost filters or invented cursor inputs: %+v", got)
			}
		})
	}
}

func TestCompileListQueryExclusions(t *testing.T) {
	compiled, err := compileList(t, listCatalog, func(d *Definition) {
		source := d.DataSources["examples"]
		source.Read.Inputs = nil
		source.Constraints = nil
		source.Attributes["parentId"] = Attribute{Exclude: true}
		d.DataSources["examples"] = source
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, attribute := range compiled.DataSources[0].Attributes {
		if attribute.Name == "parent_id" {
			t.Fatal("excluded query was exposed")
		}
	}
	for _, input := range compiled.DataSources[0].Read.Inputs {
		if input.Name == "parentId" {
			t.Fatal("excluded query was bound")
		}
	}
}
