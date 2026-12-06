package tfgen

import (
	"fmt"
	"slices"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
)

func staticProjection(value *catalog.TerraformType) (*catalog.TerraformType, error) {
	return staticProjectionWithFields(value, nil)
}

func staticProjectionWithFields(value *catalog.TerraformType, fields map[string]catalog.CompiledFieldOverride) (*catalog.TerraformType, error) {
	if value.Kind != "dynamic" {
		return value, nil
	}
	if len(fields) > 0 && value.Schema != nil {
		if _, err := objectVariantGroups(value.Schema); err != nil {
			return nil, err
		}
		return catalog.ObjectProjection(value.Schema)
	}
	if value.Schema == nil || len(value.Schema.AllOf)+len(value.Schema.OneOf)+len(value.Schema.AnyOf) == 0 {
		return nil, fmt.Errorf("dynamic or recursive schema requires an explicit supported projection")
	}
	if _, err := objectVariantGroups(value.Schema); err != nil {
		return nil, err
	}
	return catalog.ObjectProjection(value.Schema)
}

func objectVariantGroups(schema *openapi3.Schema) ([][]string, error) {
	return variantGroups(schema, map[*openapi3.Schema]bool{})
}

func variantGroups(schema *openapi3.Schema, active map[*openapi3.Schema]bool) ([][]string, error) {
	if schema == nil {
		return nil, nil
	}
	if active[schema] {
		return nil, fmt.Errorf("recursive composition requires an explicit supported projection")
	}
	active[schema] = true
	defer delete(active, schema)
	var err error
	schema, err = catalog.EffectiveSchema(schema)
	if err != nil {
		return nil, err
	}
	if len(schema.AnyOf) > 0 {
		return nil, fmt.Errorf("anyOf requires an explicit supported projection")
	}
	if schema.AdditionalProperties.Schema != nil || schema.AdditionalProperties.Has != nil && *schema.AdditionalProperties.Has {
		return nil, fmt.Errorf("composed additional properties require an explicit supported projection")
	}
	var result [][]string
	if len(schema.OneOf) > 0 {
		var group []string
		for _, variant := range schema.OneOf {
			if variant == nil || variant.Value == nil {
				return nil, fmt.Errorf("unresolved variant schema")
			}
			branch, err := catalog.EffectiveSchema(variant.Value)
			if err != nil {
				return nil, err
			}
			if branch.AdditionalProperties.Schema != nil || branch.AdditionalProperties.Has != nil && *branch.AdditionalProperties.Has {
				return nil, fmt.Errorf("composed additional properties require an explicit supported projection")
			}
			if len(branch.Properties) != 1 || len(branch.Required) != 1 || branch.Properties[branch.Required[0]] == nil || len(branch.OneOf)+len(branch.AnyOf)+len(branch.AllOf) != 0 {
				return nil, fmt.Errorf("oneOf requires distinct single-field variants for a typed object projection")
			}
			name := branch.Required[0]
			if slices.Contains(group, name) {
				return nil, fmt.Errorf("oneOf variants repeat field %q", name)
			}
			group = append(group, name)
		}
		slices.Sort(group)
		result = append(result, group)
	}
	for _, component := range schema.AllOf {
		if component == nil || component.Value == nil {
			return nil, fmt.Errorf("unresolved composition schema")
		}
		groups, err := variantGroups(component.Value, active)
		if err != nil {
			return nil, err
		}
		result = append(result, groups...)
	}
	return result, nil
}
