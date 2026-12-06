package catalog

import "github.com/getkin/kin-openapi/openapi3"

func (c *compiler) validateExcludedInputs(path string, fields map[string]CompiledFieldOverride, value *TerraformType) {
	if value == nil || len(fields) == 0 {
		return
	}
	if value.Kind == "array" {
		c.validateExcludedInputs(path, fields, value.Items)
		return
	}
	if value.Kind == "object" && value.AdditionalProperties != nil {
		c.validateExcludedInputs(path, fields, value.AdditionalProperties)
		return
	}
	if value.Kind == "dynamic" {
		var err error
		value, err = ObjectProjection(value.Schema)
		if err != nil {
			return
		}
	}
	for _, property := range value.Properties {
		field := fields[property.Name]
		if field.Exclude && (property.Required || variantProperty(value.Schema, property.Name, map[*openapi3.Schema]bool{})) {
			c.error(path+"."+property.Name, "required API fields and variant members cannot be excluded")
		}
		c.validateExcludedInputs(path+"."+property.Name+".fields", field.Fields, property.Type)
	}
}

func variantProperty(schema *openapi3.Schema, name string, active map[*openapi3.Schema]bool) bool {
	if schema == nil || active[schema] {
		return false
	}
	active[schema] = true
	defer delete(active, schema)
	for _, alternatives := range []openapi3.SchemaRefs{schema.OneOf, schema.AnyOf} {
		for _, alternative := range alternatives {
			if alternative == nil || alternative.Value == nil {
				continue
			}
			properties, _, err := objectProperties(alternative.Value)
			if err == nil && properties[name] != nil {
				return true
			}
		}
	}
	for _, component := range schema.AllOf {
		if component != nil && variantProperty(component.Value, name, active) {
			return true
		}
	}
	return false
}
