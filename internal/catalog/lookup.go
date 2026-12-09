package catalog

import (
	"fmt"
	"slices"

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
	if source.Resolve == nil {
		if lookup.Wait || len(lookup.Selectors) != 0 || len(lookup.Required) != 0 || len(lookup.Scope) != 0 || lookup.NotFoundMessage != "" {
			c.error(path+".lookup", "selector metadata requires a resolve operation")
		}
		if compiled.Read.Response != nil && compiled.Read.Response.Items {
			c.error(path+".read.response.items", "item responses require a selector resolver")
		}
		return
	}
	if lookup.Mode != "id" {
		c.error(path+".lookup.mode", "a selector resolver requires id lookup mode")
	}
	response := compiled.Resolve.Response
	if response == nil || !response.Items || len(response.Path) == 0 {
		c.error(path+".resolve.response", "selector resolvers require an item response with an explicit collection path")
		return
	}
	if compiled.Read.Method != "GET" || compiled.Read.Response == nil || compiled.Read.Response.Items {
		c.error(path+".read", "selector lookups require a final GET object read")
	}
	attrs := map[string]CompiledAttribute{}
	for _, attr := range compiled.Attributes {
		attrs[attr.Name] = attr
	}
	id, exists := attrs[lookup.Attribute]
	if !exists || id.Mode != "optional_computed" || id.Type == nil || id.Type.Kind != "string" || len(id.Default) != 0 {
		c.error(path+".lookup.attribute", "selector lookup identity must name an optional_computed string attribute without a default")
	}
	identityMapped := false
	for _, field := range response.Fields {
		if field.Attribute == lookup.Attribute && source.Pagination != nil && slices.Equal(field.Path, source.Pagination.ItemIdentity) {
			identityMapped = true
		}
	}
	if !identityMapped {
		c.error(path+".lookup.attribute", "resolver identity must map to pagination.item_identity")
	}
	readFields := map[string]CompiledField{}
	if compiled.Read.Response != nil {
		for _, field := range compiled.Read.Response.Fields {
			readFields[field.Attribute] = field
		}
	}
	if field, exists := readFields[lookup.Attribute]; !exists || field.Type == nil || field.Type.Kind != "string" {
		c.error(path+".read.response", "final GET must return the canonical string identity")
	}
	for _, input := range compiled.Read.Inputs {
		if input.Attribute != "" && input.Attribute != lookup.Attribute {
			c.error(path+".read.inputs", "final GET inputs must use only the identity or constants")
		}
	}
	if len(lookup.Selectors) == 0 {
		c.error(path+".lookup.selectors", "selector resolvers require exact-match selectors")
	}
	selectedPaths := map[string]string{}
	for _, name := range sortedKeys(lookup.Selectors) {
		attr, exists := attrs[name]
		location := path + ".lookup.selectors." + name
		if !exists || attr.Type == nil || attr.Type.Kind != "string" || attr.Mode != "optional_computed" || len(attr.Default) != 0 || name == lookup.Attribute {
			c.error(location, "selector must name an optional_computed string attribute distinct from the identity and without a default")
		}
		if field, exists := readFields[name]; !exists || field.Type == nil || field.Type.Kind != "string" {
			c.error(location, "selector must have a string field in the final GET response")
		}
		selectorPath := lookup.Selectors[name]
		if len(selectorPath) == 0 {
			c.error(location, "selector requires an explicit item string path")
			continue
		}
		key := fmt.Sprintf("%q", selectorPath)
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
	if len(lookup.Required) == 0 {
		c.error(path+".lookup.required", "selector resolvers require an explicit required selector group")
	}
	seen := map[string]bool{}
	for _, name := range lookup.Required {
		if seen[name] {
			c.error(path+".lookup.required", "duplicate required selector %q", name)
		}
		seen[name] = true
		if _, exists := lookup.Selectors[name]; !exists {
			c.error(path+".lookup.required", "required must name a selector")
		}
	}
	if len(lookup.Scope) == 0 {
		c.error(path+".lookup.scope", "selector resolvers require explicit scope selectors")
	}
	seen = map[string]bool{}
	for _, name := range lookup.Scope {
		if seen[name] {
			c.error(path+".lookup.scope", "duplicate scope selector %q", name)
		}
		seen[name] = true
		if !slices.Contains(lookup.Required, name) {
			c.error(path+".lookup.scope", "scope must name a required selector")
		}
		if !slices.ContainsFunc(compiled.Resolve.Inputs, func(input CompiledInput) bool { return input.Attribute == name }) {
			c.error(path+".lookup.scope", "scope selector %q must bind a resolve request input", name)
		}
	}
	for _, attr := range compiled.Attributes {
		if attr.Mode != "computed" && attr.Name != lookup.Attribute {
			if _, exists := lookup.Selectors[attr.Name]; !exists {
				c.error(path+".lookup.selectors", "configurable field %q must be an exact-match selector", attr.Name)
			}
		}
		if lookup.Wait && attr.Name == "timeouts" {
			c.error(path+".fields.timeouts", "timeouts is reserved for lookup waiting")
		}
	}
}
