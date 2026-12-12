package catalog

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

func (c *compiler) responsePathWhen(path string, definition *ResponsePathWhenDefinition, root *openapi3.Schema, response *CompiledResponse) *ResponsePathWhen {
	if definition == nil {
		return nil
	}
	if response.Items {
		c.error(path, "conditional response paths do not support item responses")
		return nil
	}
	if definition.Value == nil {
		c.error(path+".value", "value must be an explicit boolean")
		return nil
	}
	if definition.Path == nil {
		c.error(path+".path", "an explicit response path is required")
		return nil
	}
	if definition.NullView != "" && definition.NullView != "error" && definition.NullView != "empty" {
		c.error(path+".null_view", "null_view must be error or empty")
	}
	if definition.NullView == "empty" && len(definition.Path) == 0 {
		c.error(path+".null_view", "an empty view requires a containing response object")
	}
	envelope, _, err := fieldSchema(root, definition.Path)
	if err != nil {
		c.error(path+".path", "%s", err)
		return nil
	}
	view, err := effectiveSchema(envelope, map[*openapi3.Schema]bool{})
	if err != nil {
		c.error(path+".path", "%s", err)
		return nil
	}
	if view.WriteOnly {
		c.error(path+".path", "cannot read a write-only API envelope")
	}
	if _, _, err := objectProperties(envelope); err != nil {
		c.error(path+".path", "conditional response envelope must be an object")
		return nil
	}
	for _, field := range response.Fields {
		if field.FromRoot {
			continue
		}
		location := path + ".fields." + field.Attribute
		schema, _, err := fieldSchema(envelope, field.Path)
		if err != nil {
			c.error(location, "%s", err)
			continue
		}
		view, err := effectiveSchema(schema, map[*openapi3.Schema]bool{})
		if err != nil {
			c.error(location, "%s", err)
			continue
		}
		if view.WriteOnly {
			c.error(location, "cannot read a write-only API field")
		}
		kind, err := projectTerraformType(schema, map[*openapi3.Schema]bool{})
		if err != nil {
			c.error(location, "%s", err)
			continue
		}
		if !compatibleTypes(field.Type, kind) {
			c.error(location, "conditional response field has an incompatible type")
		}
	}
	return &ResponsePathWhen{Attribute: definition.Attribute, Value: *definition.Value, Path: slices.Clone(definition.Path), NullView: definition.NullView}
}

func (c *compiler) validateResponseSelectors(path string, attributes []CompiledAttribute, operations []CompiledOperation) {
	for _, operation := range operations {
		if operation.Response == nil || operation.Response.PathWhen == nil {
			continue
		}
		location := path + ".operations." + operation.Role + ".response.path_when.attribute"
		if strings.HasPrefix(path, "data_sources.") {
			location = path + "." + operation.Role + ".response.path_when.attribute"
		}
		name := operation.Response.PathWhen.Attribute
		index := slices.IndexFunc(attributes, func(attribute CompiledAttribute) bool { return attribute.Name == name })
		if index < 0 {
			c.error(location, "unknown selector attribute %q", name)
			continue
		}
		attribute := attributes[index]
		if !attribute.PreserveInput || attribute.Type == nil || attribute.Type.Kind != "boolean" || attribute.Mode != "optional_computed" || !booleanDefault(attribute.Default) {
			c.error(location, "response selectors require a preserved optional_computed boolean input with a boolean default")
		}
	}
}

func (c *compiler) validateOptionalImport(path string, resource CompiledResource) {
	location := path + ".identity.import_optional"
	if len(resource.Identity.ImportOptional) > 1 {
		c.error(location, "only one optional boolean import segment is supported")
	}
	for _, name := range resource.Identity.ImportOptional {
		index := slices.IndexFunc(resource.Attributes, func(attribute CompiledAttribute) bool { return attribute.Name == name })
		if index < 0 {
			c.error(location, "unknown optional import attribute %q", name)
			continue
		}
		attribute := resource.Attributes[index]
		if slices.Contains(resource.Identity.Import, name) || !attribute.PreserveInput || attribute.Type == nil || attribute.Type.Kind != "boolean" || attribute.Mode != "optional_computed" || !booleanDefault(attribute.Default) {
			c.error(location, "optional import segments require a preserved optional_computed boolean input with a boolean default")
		}
	}
}

func booleanDefault(value json.RawMessage) bool {
	return string(value) == "true" || string(value) == "false"
}
