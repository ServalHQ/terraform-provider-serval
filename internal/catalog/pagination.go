package catalog

import "github.com/getkin/kin-openapi/openapi3"

func (c *compiler) validatePagination(path string, source DataSource, compiled CompiledDataSource) {
	p := source.Pagination
	if compiled.Resolve != nil {
		compiled.Read = *compiled.Resolve
	}
	if source.Lookup.Mode != "list" && source.Resolve == nil {
		if p != nil {
			c.error(path+".pagination", "pagination requires a list or selector resolver")
		}
		return
	}
	if source.Lookup.Mode == "list" && source.Lookup.Attribute != "" {
		c.error(path+".lookup.attribute", "list lookups do not have a single lookup identity")
	}
	if p == nil {
		c.error(path+".pagination", "list lookups and selector resolvers require explicit collection pagination")
		return
	}
	if p.Mode != "" && p.Mode != "cursor" && p.Mode != "single_page" {
		c.error(path+".pagination.mode", "mode must be cursor or single_page")
	}
	if p.Mode == "single_page" {
		if p.RequestIn != "" || p.RequestToken != "" || p.RequestPageSize != "" || p.PageSize != 0 || len(p.ResponseToken) != 0 {
			c.error(path+".pagination", "single_page collections cannot declare cursor or page-size settings")
		}
	} else if p.PageSize <= 0 || p.RequestToken == "" || p.RequestPageSize == "" || p.RequestToken == p.RequestPageSize {
		c.error(path+".pagination", "pagination requires distinct request fields and a positive page size")
	}
	requestIn := p.RequestIn
	if requestIn == "" {
		requestIn = "query"
	}
	if requestIn != "query" && requestIn != "body" {
		c.error(path+".pagination.request_in", "request_in must be query or body")
	}
	for _, input := range compiled.Read.Inputs {
		name := input.Name
		if input.In == "body" && len(input.Path) == 1 {
			name = input.Path[0]
		}
		if input.In == requestIn && input.Type != nil {
			if name == p.RequestToken && input.Type.Kind != "string" || name == p.RequestPageSize && input.Type.Kind != "integer" {
				c.error(path+".pagination", "cursor must be a string parameter and page size must be an integer parameter")
			}
		}
	}
	response := compiled.Read.Response
	if response == nil {
		return
	}
	if source.Resolve != nil {
		c.validateResolverPagination(path, source, compiled)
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
	if p.Mode == "single_page" {
		// The endpoint returns the entire collection in one response.
	} else if len(p.ResponseToken) == 0 {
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

func (c *compiler) validateResolverPagination(path string, source DataSource, compiled CompiledDataSource) {
	p := source.Pagination
	if p.ItemsAttribute != "" {
		c.error(path+".pagination.items_attribute", "selector resolvers use resolve.response.path instead of an items attribute")
	}
	response := compiled.Read.Response
	if !response.Items {
		return
	}
	matches := c.operations[compiled.Read.OperationID]
	if len(matches) != 1 || matches[0].op.Responses == nil {
		return
	}
	ref := matches[0].op.Responses.Value(response.Status)
	if ref == nil || ref.Value == nil {
		return
	}
	root, err := jsonSchema(ref.Value.Content)
	if err != nil {
		return
	}
	if p.Mode == "single_page" {
		// The resolver returns the entire collection in one response.
	} else if len(p.ResponseToken) == 0 {
		c.error(path+".pagination.response_token", "a response cursor path is required")
	} else {
		cursor, _, err := fieldSchema(root, p.ResponseToken)
		if err != nil {
			c.error(path+".pagination.response_token", "%s", err)
		} else if kind, err := projectTerraformType(cursor, map[*openapi3.Schema]bool{}); err != nil || kind.Kind != "string" {
			c.error(path+".pagination.response_token", "response cursor must be a string")
		}
	}
	if len(p.ItemIdentity) == 0 {
		c.error(path+".pagination.item_identity", "items require an explicit string identity path")
		return
	}
	id, _, err := fieldSchema(response.Type.Schema, p.ItemIdentity)
	if err != nil {
		c.error(path+".pagination.item_identity", "%s", err)
	} else if kind, err := projectTerraformType(id, map[*openapi3.Schema]bool{}); err != nil || kind.Kind != "string" {
		c.error(path+".pagination.item_identity", "item identity must be a string")
	}
}
