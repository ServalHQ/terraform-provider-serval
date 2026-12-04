package catalog

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/getkin/kin-openapi/openapi3"
)

func effectiveSchema(schema *openapi3.Schema, active map[*openapi3.Schema]bool) (*openapi3.Schema, error) {
	if schema == nil {
		return nil, fmt.Errorf("unresolved schema reference")
	}
	if active[schema] {
		return nil, fmt.Errorf("recursive schema composition is not supported")
	}
	active[schema] = true
	defer delete(active, schema)
	if schema.Not != nil || schema.If != nil || schema.Then != nil || schema.Else != nil || schema.DynamicRef != "" || schema.DynamicAnchor != "" || len(schema.PatternProperties) > 0 || len(schema.PrefixItems) > 0 || schema.Contains != nil || len(schema.DependentSchemas) > 0 || len(schema.DependentRequired) > 0 || schema.PropertyNames != nil || schema.UnevaluatedItems.Has != nil || schema.UnevaluatedItems.Schema != nil || schema.UnevaluatedProperties.Has != nil || schema.UnevaluatedProperties.Schema != nil || schema.Always != nil || schema.ContentSchema != nil || schema.Discriminator != nil {
		return nil, fmt.Errorf("conditional, dynamic, tuple, dependent, and other advanced schemas are not supported")
	}
	compositions := 0
	for _, refs := range []openapi3.SchemaRefs{schema.OneOf, schema.AnyOf, schema.AllOf} {
		if len(refs) > 0 {
			compositions++
		}
	}
	if compositions == 0 {
		return schema, nil
	}
	if compositions > 1 || compositionSiblings(schema) {
		return nil, fmt.Errorf("composition with intersecting constraints is not supported")
	}
	var target *openapi3.Schema
	nullable := schema.Nullable
	if len(schema.AllOf) > 0 {
		if len(schema.AllOf) != 1 || schema.AllOf[0] == nil {
			return nil, fmt.Errorf("only single-schema allOf wrappers are supported")
		}
		target = schema.AllOf[0].Value
	} else {
		union := schema.OneOf
		if len(union) == 0 {
			union = schema.AnyOf
		}
		if len(union) != 2 {
			return nil, fmt.Errorf("only a nullable single-type union is supported")
		}
		for _, ref := range union {
			if ref == nil || ref.Value == nil {
				return nil, fmt.Errorf("unresolved union schema")
			}
			if ref.Value.Type.Is(openapi3.TypeNull) {
				plain := *ref.Value
				plain.Type = nil
				if compositionSiblings(&plain) || len(plain.OneOf)+len(plain.AnyOf)+len(plain.AllOf) > 0 {
					return nil, fmt.Errorf("constrained null union alternatives are not supported")
				}
				nullable = true
			} else if target == nil {
				target = ref.Value
			} else {
				return nil, fmt.Errorf("unions with multiple non-null alternatives are not supported")
			}
		}
		if target == nil || !nullable {
			return nil, fmt.Errorf("only a nullable single-type union is supported")
		}
	}
	resolved, err := effectiveSchema(target, active)
	if err != nil {
		return nil, err
	}
	copy := *resolved
	copy.Nullable = copy.Nullable || nullable
	copy.ReadOnly = copy.ReadOnly || schema.ReadOnly
	copy.WriteOnly = copy.WriteOnly || schema.WriteOnly
	return &copy, nil
}

func compositionSiblings(s *openapi3.Schema) bool {
	return s.Type != nil || s.Format != "" || len(s.Enum) > 0 || s.Const != nil || len(s.Properties) > 0 || len(s.Required) > 0 || s.Items != nil || s.AdditionalProperties.Has != nil || s.AdditionalProperties.Schema != nil || s.Min != nil || s.Max != nil || s.MultipleOf != nil || s.ExclusiveMin.IsSet() || s.ExclusiveMax.IsSet() || s.MinLength > 0 || s.MaxLength != nil || s.Pattern != "" || s.MinItems > 0 || s.MaxItems != nil || s.UniqueItems || s.MinProps > 0 || s.MaxProps != nil
}

func schemaKind(schema *openapi3.Schema) (string, bool, error) {
	kind := ""
	nullable := schema.Nullable
	for _, candidate := range schema.Type.Slice() {
		if candidate == openapi3.TypeNull {
			nullable = true
			continue
		}
		if kind != "" && kind != candidate {
			return "", false, fmt.Errorf("multiple non-null types are not supported")
		}
		kind = candidate
	}
	if kind == "" && (len(schema.Properties) > 0 || schema.AdditionalProperties.Schema != nil) {
		kind = openapi3.TypeObject
	}
	switch kind {
	case openapi3.TypeString, openapi3.TypeBoolean, openapi3.TypeInteger, openapi3.TypeNumber, openapi3.TypeObject, openapi3.TypeArray:
		return kind, nullable, nil
	default:
		return "", false, fmt.Errorf("a concrete supported type is required")
	}
}

func apiType(schema *openapi3.Schema, active map[*openapi3.Schema]bool) (*APIType, error) {
	if active[schema] {
		return nil, fmt.Errorf("recursive field schemas are not supported")
	}
	active[schema] = true
	defer delete(active, schema)
	resolved, err := effectiveSchema(schema, map[*openapi3.Schema]bool{})
	if err != nil {
		return nil, err
	}
	kind, nullable, err := schemaKind(resolved)
	if err != nil {
		return nil, err
	}
	result := &APIType{Kind: kind, Nullable: nullable, Format: resolved.Format, ReadOnly: resolved.ReadOnly, WriteOnly: resolved.WriteOnly, Constraints: schemaConstraints(resolved)}
	if len(resolved.Enum) > 0 {
		result.Enum, err = json.Marshal(resolved.Enum)
		if err != nil {
			return nil, err
		}
	}
	if kind == openapi3.TypeArray {
		if resolved.Items == nil {
			return nil, fmt.Errorf("array items must have a schema")
		}
		result.Items, err = apiType(resolved.Items.Value, active)
		if err != nil {
			return nil, err
		}
	}
	if kind == openapi3.TypeObject {
		result.AllowsAdditionalProperties = resolved.AdditionalProperties.Has == nil || *resolved.AdditionalProperties.Has
		for _, name := range sortedKeys(resolved.Properties) {
			ref := resolved.Properties[name]
			if ref == nil {
				return nil, fmt.Errorf("unresolved property %q", name)
			}
			typeInfo, err := apiType(ref.Value, active)
			if err != nil {
				return nil, fmt.Errorf("property %q: %w", name, err)
			}
			result.Properties = append(result.Properties, Property{Name: name, Required: slices.Contains(resolved.Required, name), Type: typeInfo})
		}
		if resolved.AdditionalProperties.Schema != nil {
			result.AdditionalProperties, err = apiType(resolved.AdditionalProperties.Schema.Value, active)
			if err != nil {
				return nil, err
			}
		} else if resolved.AdditionalProperties.Has != nil && *resolved.AdditionalProperties.Has {
			return nil, fmt.Errorf("untyped additionalProperties are not supported")
		}
	}
	return result, nil
}

func fieldSchema(root *openapi3.Schema, path []string) (*openapi3.Schema, []PathStep, error) {
	current := root
	readOnly, writeOnly := false, false
	steps := make([]PathStep, 0, len(path))
	for _, name := range path {
		if name == "" {
			return nil, nil, fmt.Errorf("field path segments must not be empty")
		}
		parent, err := effectiveSchema(current, map[*openapi3.Schema]bool{})
		if err != nil {
			return nil, nil, err
		}
		kind, nullable, err := schemaKind(parent)
		if err != nil {
			return nil, nil, err
		}
		if kind != openapi3.TypeObject {
			return nil, nil, fmt.Errorf("cannot traverse %s at %q", kind, name)
		}
		readOnly = readOnly || parent.ReadOnly
		writeOnly = writeOnly || parent.WriteOnly
		property, exists := parent.Properties[name]
		if !exists || property == nil || property.Value == nil {
			return nil, nil, fmt.Errorf("field %q does not exist", name)
		}
		steps = append(steps, PathStep{Name: name, Required: slices.Contains(parent.Required, name), Nullable: nullable})
		current = property.Value
	}
	if current == nil {
		return nil, nil, fmt.Errorf("unresolved schema")
	}
	copy := *current
	copy.ReadOnly = copy.ReadOnly || readOnly
	copy.WriteOnly = copy.WriteOnly || writeOnly
	return &copy, steps, nil
}

func schemaConstraints(schema *openapi3.Schema) map[string]json.RawMessage {
	values := map[string]any{}
	if schema.Min != nil {
		values["minimum"] = schema.Min
	}
	if schema.Max != nil {
		values["maximum"] = schema.Max
	}
	if schema.ExclusiveMin.IsSet() {
		values["exclusiveMinimum"] = schema.ExclusiveMin
	}
	if schema.ExclusiveMax.IsSet() {
		values["exclusiveMaximum"] = schema.ExclusiveMax
	}
	if schema.MultipleOf != nil {
		values["multipleOf"] = schema.MultipleOf
	}
	if schema.MinLength > 0 {
		values["minLength"] = schema.MinLength
	}
	if schema.MaxLength != nil {
		values["maxLength"] = schema.MaxLength
	}
	if schema.Pattern != "" {
		values["pattern"] = schema.Pattern
	}
	if schema.MinItems > 0 {
		values["minItems"] = schema.MinItems
	}
	if schema.MaxItems != nil {
		values["maxItems"] = schema.MaxItems
	}
	if schema.UniqueItems {
		values["uniqueItems"] = schema.UniqueItems
	}
	if schema.MinProps > 0 {
		values["minProperties"] = schema.MinProps
	}
	if schema.MaxProps != nil {
		values["maxProperties"] = schema.MaxProps
	}
	if schema.Const != nil {
		values["const"] = schema.Const
	}
	result := map[string]json.RawMessage{}
	for key, value := range values {
		data, err := json.Marshal(value)
		if err == nil {
			result[key] = data
		}
	}
	return result
}

func compatibleTypes(a, b *APIType) bool {
	if a == nil || b == nil || a.Kind != b.Kind || a.Format != b.Format {
		return false
	}
	if a.Kind == openapi3.TypeArray {
		return compatibleTypes(a.Items, b.Items)
	}
	if a.Kind == openapi3.TypeObject {
		if len(a.Properties) != len(b.Properties) {
			return false
		}
		for i, p := range a.Properties {
			if p.Name != b.Properties[i].Name || !compatibleTypes(p.Type, b.Properties[i].Type) {
				return false
			}
		}
		if (a.AdditionalProperties == nil) != (b.AdditionalProperties == nil) {
			return false
		}
		if a.AdditionalProperties != nil && !compatibleTypes(a.AdditionalProperties, b.AdditionalProperties) {
			return false
		}
	}
	return true
}
