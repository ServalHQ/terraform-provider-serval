package catalog

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/getkin/kin-openapi/openapi3"
)

func EffectiveSchema(schema *openapi3.Schema) (*openapi3.Schema, error) {
	return effectiveSchema(schema, map[*openapi3.Schema]bool{})
}

// Unwrapping is only for Terraform shape selection; API validation uses the original schema.
func effectiveSchema(schema *openapi3.Schema, active map[*openapi3.Schema]bool) (*openapi3.Schema, error) {
	if schema == nil {
		return nil, fmt.Errorf("unresolved schema reference")
	}
	if active[schema] {
		return nil, fmt.Errorf("recursive schema composition is not supported")
	}
	active[schema] = true
	defer delete(active, schema)
	if schema.Not != nil || schema.If != nil || schema.Then != nil || schema.Else != nil || schema.DynamicRef != "" || schema.DynamicAnchor != "" || len(schema.PatternProperties) > 0 || len(schema.PrefixItems) > 0 || schema.Contains != nil || len(schema.DependentSchemas) > 0 || len(schema.DependentRequired) > 0 || schema.PropertyNames != nil || schema.UnevaluatedItems.Has != nil || schema.UnevaluatedItems.Schema != nil || schema.UnevaluatedProperties.Has != nil || schema.UnevaluatedProperties.Schema != nil || schema.Always != nil || schema.ContentSchema != nil {
		return nil, fmt.Errorf("conditional, dynamic, tuple, dependent, and other advanced schemas are not supported")
	}
	var target *openapi3.Schema
	nullable := schema.Nullable
	if len(schema.AllOf) == 1 && len(schema.OneOf)+len(schema.AnyOf) == 0 && !compositionSiblings(schema) {
		if schema.AllOf[0] == nil {
			return nil, fmt.Errorf("unresolved composition schema")
		}
		target = schema.AllOf[0].Value
	} else if len(schema.AllOf) == 0 && !compositionSiblings(schema) {
		union := schema.OneOf
		if len(union) == 0 {
			union = schema.AnyOf
		}
		if len(union) == 2 && (len(schema.OneOf) == 0 || len(schema.AnyOf) == 0) {
			for _, ref := range union {
				if ref == nil || ref.Value == nil {
					return nil, fmt.Errorf("unresolved union schema")
				}
				if ref.Value.Type.Is(openapi3.TypeNull) {
					nullable = true
				} else if target == nil {
					target = ref.Value
				} else {
					return schema, nil
				}
			}
			if !nullable {
				target = nil
			}
		}
	}
	if target == nil {
		return schema, nil
	}
	resolved, err := effectiveSchema(target, active)
	if err != nil {
		return nil, err
	}
	copy := *resolved
	copy.Nullable = copy.Nullable || nullable
	copy.ReadOnly = copy.ReadOnly || schema.ReadOnly
	copy.WriteOnly = copy.WriteOnly || schema.WriteOnly
	if schema.Description != "" {
		copy.Description = schema.Description
	}
	if schema.Format != "" {
		copy.Format = schema.Format
	}
	return &copy, nil
}

func compositionSiblings(s *openapi3.Schema) bool {
	return s.Type != nil || len(s.Properties) > 0 || len(s.Required) > 0 || s.Items != nil || s.AdditionalProperties.Has != nil || s.AdditionalProperties.Schema != nil
}

func schemaKind(schema *openapi3.Schema) (string, bool, error) {
	if schema == nil {
		return "", false, fmt.Errorf("unresolved schema reference")
	}
	kind := ""
	nullable := schema.PermitsNull()
	if len(schema.OneOf)+len(schema.AnyOf)+len(schema.AllOf) > 0 {
		return "dynamic", nullable, nil
	}
	if IntegerStringSchema(schema) {
		return openapi3.TypeInteger, nullable, nil
	}
	for _, candidate := range schema.Type.Slice() {
		if candidate == openapi3.TypeNull {
			continue
		}
		if kind != "" && kind != candidate {
			return "dynamic", nullable, nil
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

func IntegerStringSchema(schema *openapi3.Schema) bool {
	if schema == nil || schema.Format != "int64" || len(schema.OneOf)+len(schema.AnyOf)+len(schema.AllOf) > 0 {
		return false
	}
	integer, text := false, false
	for _, kind := range schema.Type.Slice() {
		switch kind {
		case openapi3.TypeInteger:
			integer = true
		case openapi3.TypeString:
			text = true
		case openapi3.TypeNull:
		default:
			return false
		}
	}
	return integer && text
}

func projectTerraformType(schema *openapi3.Schema, active map[*openapi3.Schema]bool) (*TerraformType, error) {
	return projectType(schema, active, map[string]bool{})
}

func projectType(schema *openapi3.Schema, active map[*openapi3.Schema]bool, refs map[string]bool) (*TerraformType, error) {
	if active[schema] {
		return nil, fmt.Errorf("recursive field schemas are not supported")
	}
	active[schema] = true
	defer delete(active, schema)
	resolved, err := effectiveSchema(schema, map[*openapi3.Schema]bool{})
	if err != nil {
		return nil, err
	}
	kind, _, err := schemaKind(resolved)
	if err != nil {
		return nil, err
	}
	result := &TerraformType{Kind: kind, Schema: schema}
	if kind == "dynamic" {
		for _, alternatives := range []openapi3.SchemaRefs{schema.OneOf, schema.AnyOf, schema.AllOf} {
			for _, ref := range alternatives {
				if ref == nil || ref.Value == nil {
					return nil, fmt.Errorf("unresolved composition schema")
				}
				if ref.Value.Type.Is(openapi3.TypeNull) {
					continue
				}
				if _, err := projectTypeRef(ref, active, refs); err != nil {
					return nil, err
				}
			}
		}
	}
	if kind == openapi3.TypeArray {
		if resolved.Items == nil {
			return nil, fmt.Errorf("array items must have a schema")
		}
		result.Items, err = projectTypeRef(resolved.Items, active, refs)
		if err != nil {
			return nil, err
		}
	}
	if kind == openapi3.TypeObject || kind == "dynamic" {
		for _, name := range sortedKeys(resolved.Properties) {
			ref := resolved.Properties[name]
			if ref == nil {
				return nil, fmt.Errorf("unresolved property %q", name)
			}
			typeInfo, err := projectTypeRef(ref, active, refs)
			if err != nil {
				return nil, fmt.Errorf("property %q: %w", name, err)
			}
			result.Properties = append(result.Properties, Property{Name: name, Required: slices.Contains(resolved.Required, name), Type: typeInfo})
		}
		if resolved.AdditionalProperties.Schema != nil {
			result.AdditionalProperties, err = projectTypeRef(resolved.AdditionalProperties.Schema, active, refs)
			if err != nil {
				return nil, err
			}
		} else if resolved.AdditionalProperties.Has != nil && *resolved.AdditionalProperties.Has {
			result.Kind = "dynamic"
		}
	}
	return result, nil
}

func projectTypeRef(ref *openapi3.SchemaRef, active map[*openapi3.Schema]bool, refs map[string]bool) (*TerraformType, error) {
	if ref == nil || ref.Value == nil {
		return nil, fmt.Errorf("unresolved schema reference")
	}
	// Recursive component references require a dynamic Terraform value; inline cycles cannot be serialized.
	if ref.Ref != "" && (refs[ref.Ref] || active[ref.Value]) {
		return &TerraformType{Kind: "dynamic", Schema: ref.Value}, nil
	}
	if ref.Ref != "" {
		refs[ref.Ref] = true
		defer delete(refs, ref.Ref)
	}
	return projectType(ref.Value, active, refs)
}

func objectProperties(schema *openapi3.Schema) (openapi3.Schemas, []string, error) {
	if !hasObjectShape(schema, map[*openapi3.Schema]bool{}) {
		return nil, nil, fmt.Errorf("an object schema is required")
	}
	return collectObjectProperties(schema, map[*openapi3.Schema]bool{})
}

func ObjectProjection(schema *openapi3.Schema) (*TerraformType, error) {
	properties, required, err := objectProperties(schema)
	if err != nil {
		return nil, err
	}
	result := &TerraformType{Kind: "object", Schema: schema}
	for _, name := range sortedKeys(properties) {
		child, err := projectTypeRef(properties[name], map[*openapi3.Schema]bool{schema: true}, map[string]bool{})
		if err != nil {
			return nil, fmt.Errorf("property %q: %w", name, err)
		}
		result.Properties = append(result.Properties, Property{Name: name, Required: slices.Contains(required, name), Type: child})
	}
	return result, nil
}

func hasObjectShape(schema *openapi3.Schema, active map[*openapi3.Schema]bool) bool {
	if schema == nil || active[schema] {
		return false
	}
	active[schema] = true
	defer delete(active, schema)
	if schema.Type != nil {
		object := false
		for _, kind := range schema.Type.Slice() {
			if kind != openapi3.TypeObject && kind != openapi3.TypeNull {
				return false
			}
			object = object || kind == openapi3.TypeObject
		}
		return object
	}
	if len(schema.Properties) > 0 || schema.AdditionalProperties.Schema != nil || schema.AdditionalProperties.Has != nil {
		return true
	}
	for _, ref := range schema.AllOf {
		if ref != nil && hasObjectShape(ref.Value, active) {
			return true
		}
	}
	for _, alternatives := range []openapi3.SchemaRefs{schema.OneOf, schema.AnyOf} {
		if len(alternatives) == 0 {
			continue
		}
		object := false
		for _, ref := range alternatives {
			if ref == nil || ref.Value == nil {
				return false
			}
			if ref.Value.Type.Is(openapi3.TypeNull) {
				continue
			}
			if !hasObjectShape(ref.Value, active) {
				return false
			}
			object = true
		}
		if object {
			return true
		}
	}
	return false
}

// This indexes possible fields, not a merged validation schema. Variant requirements remain in Schema.
func collectObjectProperties(schema *openapi3.Schema, active map[*openapi3.Schema]bool) (openapi3.Schemas, []string, error) {
	if schema == nil {
		return nil, nil, fmt.Errorf("unresolved schema reference")
	}
	if active[schema] {
		return nil, nil, fmt.Errorf("recursive object composition is not supported")
	}
	active[schema] = true
	defer delete(active, schema)
	resolved, err := effectiveSchema(schema, map[*openapi3.Schema]bool{})
	if err != nil {
		return nil, nil, err
	}
	properties := openapi3.Schemas{}
	required := slices.Clone(resolved.Required)
	add := func(fields openapi3.Schemas) error {
		for _, name := range sortedKeys(fields) {
			ref := fields[name]
			if ref == nil || ref.Value == nil {
				return fmt.Errorf("unresolved property %q", name)
			}
			if old, exists := properties[name]; exists && old.Value != ref.Value {
				a, aerr := json.Marshal(old)
				b, berr := json.Marshal(ref)
				if aerr != nil || berr != nil || string(a) != string(b) {
					return fmt.Errorf("property %q has ambiguous composition schemas", name)
				}
			}
			if resolved.ReadOnly || resolved.WriteOnly {
				copy := *ref.Value
				copy.ReadOnly = copy.ReadOnly || resolved.ReadOnly
				copy.WriteOnly = copy.WriteOnly || resolved.WriteOnly
				ref = &openapi3.SchemaRef{Value: &copy}
			}
			properties[name] = ref
		}
		return nil
	}
	if err := add(resolved.Properties); err != nil {
		return nil, nil, err
	}
	for group, refs := range []openapi3.SchemaRefs{resolved.AllOf, resolved.OneOf, resolved.AnyOf} {
		var commonRequired []string
		for i, ref := range refs {
			if ref == nil || ref.Value == nil {
				return nil, nil, fmt.Errorf("unresolved composition schema")
			}
			fields, childRequired, err := collectObjectProperties(ref.Value, active)
			if err != nil {
				return nil, nil, err
			}
			if err := add(fields); err != nil {
				return nil, nil, err
			}
			if i == 0 {
				commonRequired = slices.Clone(childRequired)
			} else {
				commonRequired = slices.DeleteFunc(commonRequired, func(name string) bool { return !slices.Contains(childRequired, name) })
			}
			if group == 0 {
				required = append(required, childRequired...)
			}
		}
		if len(refs) > 0 {
			required = append(required, commonRequired...)
		}
	}
	slices.Sort(required)
	return properties, slices.Compact(required), nil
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
		if kind != openapi3.TypeObject && kind != "dynamic" {
			return nil, nil, fmt.Errorf("cannot traverse %s at %q", kind, name)
		}
		readOnly = readOnly || parent.ReadOnly
		writeOnly = writeOnly || parent.WriteOnly
		properties, required, err := objectProperties(parent)
		if err != nil {
			return nil, nil, err
		}
		property, exists := properties[name]
		if !exists {
			return nil, nil, fmt.Errorf("field %q does not exist", name)
		}
		steps = append(steps, PathStep{Name: name, Required: slices.Contains(required, name), Nullable: nullable})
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

func compatibleTypes(a, b *TerraformType) bool {
	if a == nil || b == nil {
		return false
	}
	if a.Kind == "dynamic" || b.Kind == "dynamic" {
		return true
	}
	if a.Kind != b.Kind {
		return false
	}
	if a.Kind == openapi3.TypeArray {
		return compatibleTypes(a.Items, b.Items)
	}
	if a.Kind == openapi3.TypeObject {
		shared := false
		for _, p := range a.Properties {
			for _, q := range b.Properties {
				if p.Name == q.Name {
					shared = true
					if !compatibleTypes(p.Type, q.Type) {
						return false
					}
				}
			}
		}
		if len(a.Properties) > 0 && len(b.Properties) > 0 && !shared {
			return false
		}
		if a.AdditionalProperties != nil && b.AdditionalProperties != nil && !compatibleTypes(a.AdditionalProperties, b.AdditionalProperties) {
			return false
		}
	}
	return true
}

// Only Terraform field shapes are combined; each binding retains its own API validation schema.
func mergeTerraformTypes(a, b *TerraformType) (*TerraformType, error) {
	if !compatibleTypes(a, b) {
		return nil, fmt.Errorf("incompatible Terraform field shapes")
	}
	result := *a
	if a.Kind == "dynamic" || b.Kind == "dynamic" {
		result.Kind = "dynamic"
		result.Items, result.Properties, result.AdditionalProperties = nil, nil, nil
		return &result, nil
	}
	if a.Kind == openapi3.TypeArray {
		items, err := mergeTerraformTypes(a.Items, b.Items)
		if err != nil {
			return nil, err
		}
		result.Items = items
	}
	if a.Kind == openapi3.TypeObject {
		properties := map[string]Property{}
		for _, field := range a.Properties {
			properties[field.Name] = field
		}
		for _, field := range b.Properties {
			if prior, exists := properties[field.Name]; exists {
				typeInfo, err := mergeTerraformTypes(prior.Type, field.Type)
				if err != nil {
					return nil, err
				}
				prior.Type = typeInfo
				properties[field.Name] = prior
			} else {
				properties[field.Name] = field
			}
		}
		result.Properties = make([]Property, 0, len(properties))
		for _, name := range sortedKeys(properties) {
			result.Properties = append(result.Properties, properties[name])
		}
		if a.AdditionalProperties != nil && b.AdditionalProperties != nil {
			additional, err := mergeTerraformTypes(a.AdditionalProperties, b.AdditionalProperties)
			if err != nil {
				return nil, err
			}
			result.AdditionalProperties = additional
		} else if b.AdditionalProperties != nil {
			result.AdditionalProperties = b.AdditionalProperties
		}
	}
	return &result, nil
}
