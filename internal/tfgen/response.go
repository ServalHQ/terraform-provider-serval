package tfgen

import (
	"fmt"
	"strings"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
)

func renderResponseProjection(value *catalog.TerraformType, fields map[string]catalog.CompiledFieldOverride) (string, error) {
	return responseProjection(value, fields, map[*openapi3.Schema]bool{})
}

func responseProjection(value *catalog.TerraformType, overrides map[string]catalog.CompiledFieldOverride, active map[*openapi3.Schema]bool) (string, error) {
	if value == nil {
		return "", fmt.Errorf("missing response type")
	}
	if value.Schema != nil {
		if active[value.Schema] && len(overrides) == 0 {
			return "", fmt.Errorf("recursive response requires an explicit supported projection")
		}
		schema, previous := value.Schema, active[value.Schema]
		active[value.Schema] = true
		defer func() { active[schema] = previous }()
	}
	value, err := staticProjectionWithFields(value, overrides)
	if err != nil {
		return "", err
	}
	metadata, err := effectiveTypeSchema(value)
	if err != nil {
		return "", err
	}
	if catalog.IntegerStringSchema(metadata) {
		return "&apijson.ResponseProjection{IntegerString:true}", nil
	}
	var fields []string
	if value.Items != nil {
		child, err := responseProjection(value.Items, overrides, active)
		if err != nil {
			return "", err
		}
		if child != "nil" {
			fields = append(fields, "Element:"+child)
		}
	}
	if value.AdditionalProperties != nil {
		child, err := responseProjection(value.AdditionalProperties, overrides, active)
		if err != nil {
			return "", err
		}
		if child != "nil" {
			fields = append(fields, "AdditionalProperties:"+child)
		}
	}
	var properties []string
	for _, property := range value.Properties {
		if overrides[property.Name].Exclude {
			continue
		}
		child, err := responseProjection(property.Type, overrides[property.Name].Fields, active)
		if err != nil {
			return "", fmt.Errorf("%s: %w", property.Name, err)
		}
		if child != "nil" {
			properties = append(properties, fmt.Sprintf("%q:%s", property.Name, child))
		}
	}
	if len(properties) > 0 {
		fields = append(fields, "Fields:map[string]*apijson.ResponseProjection{"+strings.Join(properties, ",")+"}")
	}
	if len(fields) == 0 {
		return "nil", nil
	}
	return "&apijson.ResponseProjection{" + strings.Join(fields, ",") + "}", nil
}
