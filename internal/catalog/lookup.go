package catalog

import (
	"fmt"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

func responseItemSchema(schema *openapi3.Schema) (*openapi3.Schema, error) {
	projected, err := projectTerraformType(schema, map[*openapi3.Schema]bool{})
	if err != nil {
		return nil, err
	}
	if projected.Kind != "array" || projected.Items == nil || projected.Items.Kind != "object" {
		return nil, fmt.Errorf("item response path must name an array of objects")
	}
	return projected.Items.Schema, nil
}

func (c *compiler) validateLookup(path string, source DataSource, compiled CompiledDataSource) {
	lookup := source.Lookup
	response := compiled.Read.Response
	if lookup.Mode != "single" {
		if lookup.Wait || len(lookup.Selectors) != 0 || len(lookup.Scope) != 0 || lookup.NotFoundMessage != "" {
			c.error(path+".lookup", "selectors, scope, wait, and not_found_message require single lookup mode")
		}
		if response != nil && response.Items {
			c.error(path+".read.response.items", "item responses require single lookup mode")
		}
		return
	}
	if response == nil || !response.Items || len(response.Path) == 0 {
		c.error(path+".read.response", "single lookups require an item response with an explicit collection path")
		return
	}
	attrs := map[string]CompiledAttribute{}
	for _, attr := range compiled.Attributes {
		attrs[attr.Name] = attr
	}
	id, exists := attrs[lookup.Attribute]
	if !exists || id.Mode != "computed" || id.Type == nil || id.Type.Kind != "string" {
		c.error(path+".lookup.attribute", "single lookup identity must name a computed string attribute")
	}
	identityMapped := false
	for _, field := range response.Fields {
		if field.Attribute == lookup.Attribute && source.Pagination != nil && slices.Equal(field.Path, source.Pagination.ItemIdentity) {
			identityMapped = true
		}
	}
	if !identityMapped {
		c.error(path+".lookup.attribute", "identity must map to pagination.item_identity")
	}
	if len(lookup.Selectors) == 0 {
		c.error(path+".lookup.selectors", "single lookups require exact-match selectors")
	}
	selectedPaths := map[string]string{}
	for _, name := range sortedKeys(lookup.Selectors) {
		attr, exists := attrs[name]
		location := path + ".lookup.selectors." + name
		if !exists || attr.Type == nil || attr.Type.Kind != "string" || attr.Mode != "required" && attr.Mode != "optional" {
			c.error(location, "selector must name a required or optional string attribute")
		}
		selectorPath := lookup.Selectors[name]
		if len(selectorPath) == 0 {
			c.error(location, "selector requires an explicit item string path")
			continue
		}
		key := strings.Join(selectorPath, ".")
		if prior, exists := selectedPaths[key]; exists {
			c.error(location, "selector path duplicates %s", prior)
		}
		selectedPaths[key] = name
		schema, _, err := fieldSchema(response.Type.Schema, selectorPath)
		if err != nil {
			c.error(location, "%s", err)
			continue
		}
		kind, err := projectTerraformType(schema, map[*openapi3.Schema]bool{})
		if err != nil || kind.Kind != "string" {
			c.error(location, "selector item path must have string type")
		}
	}
	if len(lookup.Scope) == 0 {
		c.error(path+".lookup.scope", "single lookups require explicit required scope selectors")
	}
	seen := map[string]bool{}
	for _, name := range lookup.Scope {
		if seen[name] {
			c.error(path+".lookup.scope", "duplicate scope selector %q", name)
		}
		seen[name] = true
		if _, exists := lookup.Selectors[name]; !exists || attrs[name].Mode != "required" {
			c.error(path+".lookup.scope", "scope must name a required selector")
		}
		bound := slices.ContainsFunc(compiled.Read.Inputs, func(input CompiledInput) bool { return input.Attribute == name })
		if !bound {
			c.error(path+".lookup.scope", "scope selector %q must bind a read request input", name)
		}
	}
	for _, attr := range compiled.Attributes {
		if attr.Mode != "computed" {
			if _, exists := lookup.Selectors[attr.Name]; !exists {
				c.error(path+".lookup.selectors", "configurable field %q must be an exact-match selector", attr.Name)
			}
		}
		if lookup.Wait && attr.Name == "timeouts" {
			c.error(path+".fields.timeouts", "timeouts is reserved for lookup waiting")
		}
	}
}
