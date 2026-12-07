package catalog

import "github.com/getkin/kin-openapi/openapi3"

func (c *compiler) validatePagination(path string, source DataSource, compiled CompiledDataSource) {
	p := source.Pagination
	if source.Lookup.Mode != "list" {
		if p != nil {
			c.error(path+".pagination", "pagination requires list lookup mode")
		}
		return
	}
	if source.Lookup.Attribute != "" {
		c.error(path+".lookup.attribute", "list lookups do not have a single lookup identity")
	}
	if p == nil {
		c.error(path+".pagination", "list lookups require explicit cursor pagination")
		return
	}
	if p.PageSize <= 0 || p.RequestToken == "" || p.RequestPageSize == "" || p.RequestToken == p.RequestPageSize {
		c.error(path+".pagination", "pagination requires distinct query parameters and a positive page size")
	}
	for _, input := range compiled.Read.Inputs {
		if input.In == "query" && input.Type != nil {
			if input.Name == p.RequestToken && input.Type.Kind != "string" || input.Name == p.RequestPageSize && input.Type.Kind != "integer" {
				c.error(path+".pagination", "cursor must be a string parameter and page size must be an integer parameter")
			}
		}
	}
	response := compiled.Read.Response
	if response == nil {
		return
	}
	if len(response.Path) != 0 || response.NullView != "" {
		c.error(path+".read.response", "list responses must use the root response envelope")
	}
	for _, field := range response.Fields {
		if field.Attribute != p.ItemsAttribute {
			c.error(path+".read.response", "list responses expose only the aggregated items; exclude page-level metadata")
		}
	}
	if len(p.ResponseToken) == 0 {
		c.error(path+".pagination.response_token", "a response cursor path is required")
	} else if cursor, _, err := fieldSchema(response.Type.Schema, p.ResponseToken); err != nil {
		c.error(path+".pagination.response_token", "%s", err)
	} else if kind, err := projectTerraformType(cursor, map[*openapi3.Schema]bool{}); err != nil || kind.Kind != "string" {
		c.error(path+".pagination.response_token", "response cursor must be a string")
	}
	found := false
	for _, attribute := range compiled.Attributes {
		if attribute.Name != p.ItemsAttribute {
			continue
		}
		found = true
		if attribute.Mode != "computed" || attribute.Type == nil || attribute.Type.Kind != "array" || attribute.Collection != "list" {
			c.error(path+".pagination.items_attribute", "items must name a computed list attribute")
			continue
		}
		item := attribute.Type.Items
		if item == nil || len(p.ItemIdentity) == 0 {
			c.error(path+".pagination.item_identity", "list items require an object with an explicit string identity path")
			continue
		}
		if _, err := ObjectProjection(item.Schema); err != nil {
			c.error(path+".pagination.item_identity", "list items require an object: %s", err)
			continue
		}
		id, _, err := fieldSchema(item.Schema, p.ItemIdentity)
		if err != nil {
			c.error(path+".pagination.item_identity", "%s", err)
		} else if kind, err := projectTerraformType(id, map[*openapi3.Schema]bool{}); err != nil || kind.Kind != "string" {
			c.error(path+".pagination.item_identity", "item identity must be a string")
		}
	}
	if !found {
		c.error(path+".pagination.items_attribute", "unknown items attribute")
	}
}
