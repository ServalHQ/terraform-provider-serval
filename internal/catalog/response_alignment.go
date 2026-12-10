package catalog

import "slices"

func (c *compiler) validateResponseAlignment(location string, attribute CompiledAttribute, operations []CompiledOperation) {
	if attribute.AlignBy == nil {
		return
	}
	path := location + ".align_by"
	if len(attribute.AlignBy) == 0 {
		c.error(path, "align_by requires at least one key")
		return
	}
	if attribute.Mode == "computed" || attribute.Collection != "list" || attribute.Type == nil || attribute.Type.Kind != "array" || attribute.Type.Items == nil || attribute.Type.Items.Kind != "object" {
		c.error(path, "align_by requires a configurable top-level list of objects")
		return
	}
	seen := map[string]bool{}
	for _, key := range attribute.AlignBy {
		if key == "" || seen[key] {
			c.error(path, "alignment keys must be nonempty and unique")
			continue
		}
		seen[key] = true
		var selected *Property
		for _, property := range attribute.Type.Items.Properties {
			override := attribute.Fields[property.Name]
			if !override.Exclude && override.TerraformName(property.Name) == key {
				copy := property
				selected = &copy
				break
			}
		}
		if selected == nil || selected.Type == nil || !slices.Contains([]string{"string", "integer", "number", "boolean"}, selected.Type.Kind) {
			c.error(path, "alignment key %q must name a scalar object field using its Terraform name", key)
			continue
		}
		override := attribute.Fields[selected.Name]
		writable, required := false, false
		for _, operation := range operations {
			if operation.Role == "create" || operation.Role == "update" {
				for _, input := range operation.Inputs {
					if input.Attribute != attribute.Name {
						continue
					}
					for _, property := range listProperties(input.Type) {
						if property.Name == selected.Name && property.Type != nil && (property.Type.Schema == nil || !property.Type.Schema.ReadOnly) {
							writable = true
							required = required || property.Required
						}
					}
				}
			}
			if operation.Response != nil {
				for _, field := range operation.Response.Fields {
					if field.Attribute != attribute.Name {
						continue
					}
					if !slices.ContainsFunc(listProperties(field.Type), func(property Property) bool { return property.Name == selected.Name }) {
						c.error(path, "alignment key %q is absent from the %s response", key, operation.Role)
					}
				}
			}
		}
		if override.Mode != "" {
			required = override.Mode == "required"
		}
		if !writable || !required || override.Mode == "computed" || override.Mode == "optional_computed" {
			c.error(path, "alignment key %q must be a required writable field", key)
		}
	}
}

func listProperties(value *TerraformType) []Property {
	if value == nil || value.Kind != "array" || value.Items == nil || value.Items.Kind != "object" {
		return nil
	}
	return value.Items.Properties
}
