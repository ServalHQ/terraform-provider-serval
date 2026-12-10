package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
)

func (c *compiler) fieldRules(path string, definition Attribute, kind *TerraformType, fallback json.RawMessage) ([]string, *int64) {
	if definition.Pattern != "" {
		if kind == nil || kind.Kind != "string" || definition.Mode == "computed" {
			c.error(path+".pattern", "pattern requires a configurable string")
		} else if pattern, err := regexp.Compile(definition.Pattern); err != nil {
			c.error(path+".pattern", "invalid regular expression: %s", err)
		} else {
			if len(fallback) > 0 && !bytes.Equal(bytes.TrimSpace(fallback), []byte("null")) {
				var value string
				if json.Unmarshal(fallback, &value) != nil || !pattern.MatchString(value) {
					c.error(path+".default", "default must satisfy pattern")
				}
			}
			for _, value := range definition.AllowedValues {
				if !pattern.MatchString(value) {
					c.error(path+".allowed_values", "allowed values must satisfy pattern")
				}
			}
		}
	}
	if definition.AllowedValues != nil {
		if kind == nil || kind.Kind != "string" || len(definition.AllowedValues) == 0 || definition.Mode == "computed" {
			c.error(path+".allowed_values", "allowed_values require a configurable string and a nonempty list")
		} else {
			for index, value := range definition.AllowedValues {
				if slices.Contains(definition.AllowedValues[:index], value) {
					c.error(path+".allowed_values", "allowed values must be distinct")
				}
				if kind.Schema != nil {
					if err := c.validateValue(kind.Schema, value); err != nil {
						c.error(path+".allowed_values", "allowed value does not satisfy the API schema: %s", err)
					}
				}
			}
			if len(fallback) > 0 {
				var value string
				if json.Unmarshal(fallback, &value) != nil || !slices.Contains(definition.AllowedValues, value) {
					c.error(path+".default", "default must be one of allowed_values")
				}
			}
		}
	}
	if definition.Minimum != nil {
		if kind == nil || kind.Kind != "integer" || definition.Mode == "computed" {
			c.error(path+".minimum", "minimum requires a configurable integer")
		} else {
			if kind.Schema != nil {
				if err := c.validateValue(kind.Schema, json.Number(strconv.FormatInt(*definition.Minimum, 10))); err != nil {
					c.error(path+".minimum", "minimum does not satisfy the API schema: %s", err)
				}
			}
			if len(fallback) > 0 {
				var value int64
				if json.Unmarshal(fallback, &value) != nil || value < *definition.Minimum {
					c.error(path+".default", "default must satisfy minimum")
				}
			}
		}
	}
	var minimum *int64
	if definition.Minimum != nil {
		value := *definition.Minimum
		minimum = &value
	}
	return slices.Clone(definition.AllowedValues), minimum
}

func (c *compiler) nestedDefaultRules(path string, kind *TerraformType, fields map[string]CompiledFieldOverride, value json.RawMessage) {
	if kind == nil || len(fields) == 0 || len(value) == 0 || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
		return
	}
	if kind.Kind == "array" {
		var elements []json.RawMessage
		if json.Unmarshal(value, &elements) != nil {
			return
		}
		for index, element := range elements {
			c.nestedDefaultRules(fmt.Sprintf("%s[%d]", path, index), kind.Items, fields, element)
		}
		return
	}
	if kind.Kind == "dynamic" {
		var err error
		kind, err = ObjectProjection(kind.Schema)
		if err != nil {
			return
		}
	}
	if kind.Kind != "object" {
		return
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(value, &object) != nil {
		return
	}
	if kind.AdditionalProperties != nil {
		for _, name := range sortedKeys(object) {
			c.nestedDefaultRules(path+"["+strconv.Quote(name)+"]", kind.AdditionalProperties, fields, object[name])
		}
		return
	}
	for _, property := range kind.Properties {
		child, present := object[property.Name]
		if !present || bytes.Equal(bytes.TrimSpace(child), []byte("null")) {
			continue
		}
		field := fields[property.Name]
		location := path + "." + property.Name
		c.fieldRules(location, Attribute{AllowedValues: field.AllowedValues, Minimum: field.Minimum}, property.Type, child)
		c.nestedDefaultRules(location, property.Type, field.Fields, child)
	}
}
