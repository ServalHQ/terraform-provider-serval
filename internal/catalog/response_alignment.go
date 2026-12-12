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
	// Match the schema renderer: either write operation makes a child writable,
	// but only create establishes its inferred Terraform requiredness.
	writable, createRequired := map[string]bool{}, map[string]bool{}
	for _, operation := range operations {
		if operation.Role != "create" && operation.Role != "update" {
			continue
		}
		for _, input := range operation.Inputs {
			if input.Attribute != attribute.Name {
				continue
			}
			for _, property := range listProperties(input.Type) {
				if property.Type == nil {
					continue
				}
				if property.Type.Schema != nil {
					metadata, err := EffectiveSchema(property.Type.Schema)
					if err != nil {
						c.error(path, "write field %q: %s", property.Name, err)
						continue
					}
					if metadata.ReadOnly {
						continue
					}
				}
				writable[property.Name] = true
				if operation.Role == "create" && property.Required {
					createRequired[property.Name] = true
				}
			}
		}
	}
	// A partial tuple cannot distinguish rows whose remaining configured values
	// differ. Requiring the whole writable row makes duplicate tuples equivalent
	// in configuration, so consuming them in API order cannot swap user values.
	for _, property := range attribute.Type.Items.Properties {
		override := attribute.Fields[property.Name]
		if writable[property.Name] && !override.Exclude && override.Mode != "computed" {
			name := override.TerraformName(property.Name)
			if !slices.Contains(attribute.AlignBy, name) {
				c.error(path, "alignment must include every writable configurable row field; missing %q", name)
			}
		}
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
		required := createRequired[selected.Name]
		for _, operation := range operations {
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
		if !writable[selected.Name] || !required {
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
