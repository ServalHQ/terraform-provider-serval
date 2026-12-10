package tfgen

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
)

func renderResponseProjection(value *catalog.TerraformType, fields map[string]catalog.CompiledFieldOverride) (string, error) {
	return responseProjection(value, fields, nil, map[*openapi3.Schema]bool{})
}

func responseProjection(value *catalog.TerraformType, overrides map[string]catalog.CompiledFieldOverride, defaultValue json.RawMessage, active map[*openapi3.Schema]bool) (string, error) {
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
	var fields []string
	if len(defaultValue) > 0 {
		fields = append(fields, "Default:json.RawMessage("+strconv.Quote(string(defaultValue))+")")
	}
	if catalog.IntegerStringSchema(metadata) {
		fields = append(fields, "IntegerString:true")
	}
	if value.Items != nil {
		child, err := responseProjection(value.Items, overrides, nil, active)
		if err != nil {
			return "", err
		}
		if child != "nil" {
			fields = append(fields, "Element:"+child)
		}
	}
	if value.AdditionalProperties != nil {
		child, err := responseProjection(value.AdditionalProperties, overrides, nil, active)
		if err != nil {
			return "", err
		}
		if child != "nil" {
			fields = append(fields, "AdditionalProperties:"+child)
		}
	}
	var properties []string
	for _, property := range value.Properties {
		override := overrides[property.Name]
		if override.Exclude {
			continue
		}
		var childDefault json.RawMessage
		if override.ResponseDefault {
			childDefault = override.Default
		}
		child, err := responseProjection(property.Type, override.Fields, childDefault, active)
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
