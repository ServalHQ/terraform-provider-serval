package tfgen

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/format"
	"go/token"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/ServalHQ/terraform-provider-serval/internal/apijson"
	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	typehelpers "github.com/ServalHQ/terraform-provider-serval/internal/types"
	"github.com/getkin/kin-openapi/openapi3"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	resourceschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const frameworkImport = "github.com/hashicorp/terraform-plugin-framework/"
const customfieldImport = "github.com/ServalHQ/terraform-provider-serval/internal/customfield"
const typeHelpersImport = "github.com/ServalHQ/terraform-provider-serval/internal/types"

func TerraformName(name string) string { return catalog.TerraformName(name) }

func GoName(name string) string {
	initialisms := map[string]string{"id": "ID", "ids": "IDs", "api": "API", "http": "HTTP", "https": "HTTPS", "url": "URL", "uri": "URI", "json": "JSON", "uuid": "UUID", "ip": "IP", "sql": "SQL", "tls": "TLS"}
	parts := strings.FieldsFunc(TerraformName(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for i, part := range parts {
		if value, ok := initialisms[part]; ok {
			parts[i] = value
		} else {
			runes := []rune(part)
			runes[0] = unicode.ToUpper(runes[0])
			parts[i] = string(runes)
		}
	}
	name = strings.Join(parts, "")
	if name != "" && unicode.IsDigit([]rune(name)[0]) {
		name = "Field" + name
	}
	return name
}

type schemaRenderer struct {
	dataSource          bool
	identity            string
	identityDescription string
	modelImports        map[string]bool
	schemaImports       map[string]bool
	models              map[string]string
	active              map[*catalog.TerraformType]bool
	activeSchemas       map[*openapi3.Schema]bool
}

type renderedType struct {
	model       string
	typeExpr    string
	attribute   string
	parts       []string
	category    string
	objectModel string
	children    string
	element     *renderedType
	properties  []renderedProperty
	validators  []string
}

type renderedProperty struct {
	name     string
	field    string
	typeInfo renderedType
}

type writeShapes struct {
	create []*catalog.TerraformType
	update []*catalog.TerraformType
	known  bool
}

func RenderSchemas(name string, dataSource bool, attributes []catalog.CompiledAttribute, constraints []catalog.Constraint, operations ...catalog.CompiledOperation) ([]byte, []byte, error) {
	return renderSchemas(name, dataSource, "", attributes, constraints, operations...)
}

func renderSchemas(name string, dataSource bool, identity string, attributes []catalog.CompiledAttribute, constraints []catalog.Constraint, operations ...catalog.CompiledOperation) ([]byte, []byte, error) {
	return renderSchemasWithLookup(name, dataSource, identity, attributes, constraints, catalog.Lookup{}, operations...)
}

func renderSchemasWithLookup(name string, dataSource bool, identity string, attributes []catalog.CompiledAttribute, constraints []catalog.Constraint, lookup catalog.Lookup, operations ...catalog.CompiledOperation) ([]byte, []byte, error) {
	if !token.IsIdentifier(name) || token.Lookup(name).IsKeyword() {
		return nil, nil, fmt.Errorf("invalid generated package name %q", name)
	}
	r := &schemaRenderer{dataSource: dataSource, modelImports: map[string]bool{}, schemaImports: map[string]bool{}, models: map[string]string{}, active: map[*catalog.TerraformType]bool{}, activeSchemas: map[*openapi3.Schema]bool{}}
	r.identity = identity
	r.identityDescription = "The ID of the object."
	for _, operation := range operations {
		if operation.Role != "read" {
			continue
		}
		for _, input := range operation.Inputs {
			if input.Attribute != identity {
				continue
			}
			metadata, err := effectiveTypeSchema(input.Type)
			if err != nil {
				return nil, nil, err
			}
			if metadata != nil && metadata.Description != "" {
				r.identityDescription = metadata.Description
			}
		}
	}
	schemaPath := "resource"
	if dataSource {
		schemaPath = "datasource"
	}
	r.schemaImports[frameworkImport+schemaPath+"/schema"] = true
	r.schemaImports[frameworkImport+schemaPath] = true
	r.schemaImports[frameworkImport+"attr"] = true
	r.schemaImports["context"] = true
	attributes = append([]catalog.CompiledAttribute(nil), attributes...)
	sort.Slice(attributes, func(i, j int) bool { return attributes[i].Name < attributes[j].Name })
	var model, schema strings.Builder
	model.WriteString("type Model struct {\n")
	if lookup.Wait {
		r.modelImports["github.com/hashicorp/terraform-plugin-framework-timeouts/datasource/timeouts"] = true
		r.schemaImports["github.com/hashicorp/terraform-plugin-framework-timeouts/datasource/timeouts"] = true
		model.WriteString("Timeouts timeouts.Value `tfsdk:\"timeouts\" json:\"timeouts\"`\n")
	}
	description := "Manages Serval " + strings.ReplaceAll(name, "_", " ") + " configuration."
	if dataSource {
		description = "Reads Serval " + strings.ReplaceAll(name, "_", " ") + " data."
	}
	if len(lookup.Selectors) > 0 {
		description = "Reads a Serval object by `" + lookup.Attribute + "`, or by the complete selector group `" + strings.Join(lookup.Required, "` and `") + "`. Do not combine the ID with any selector. Selectors use exact, case-sensitive matching; no match or multiple matches is an error. Both input styles return the canonical Serval ID and the full GET attributes. This data source does not create, adopt, or delete the object."
		if lookup.Wait {
			description += " An optional read timeout polls only an empty successful selector lookup; waiting does not trigger integration sync."
		}
	}
	fmt.Fprintf(&schema, "func Schema(ctx context.Context) schema.Schema {\nreturn schema.Schema{MarkdownDescription: %q, Attributes: map[string]schema.Attribute{\n", description)
	seen := map[string]string{}
	for _, attribute := range attributes {
		field := GoName(attribute.Name)
		if err := uniqueField(seen, field, attribute.Name); err != nil {
			return nil, nil, err
		}
		writes := writeShapes{known: len(operations) != 0}
		for _, operation := range operations {
			for _, input := range operation.Inputs {
				if input.Attribute != attribute.Name {
					continue
				}
				if operation.Role == "create" {
					writes.create = append(writes.create, input.Type)
				} else if operation.Role == "update" {
					writes.update = append(writes.update, input.Type)
				}
			}
		}
		typeInfo, err := r.renderType(attribute.Type, "Model"+field, attribute.Name, attribute.Mode == "computed", attribute.Collection, attribute.Fields, writes)
		if err != nil {
			return nil, nil, err
		}
		fmt.Fprintf(&model, "%s %s `tfsdk:%q json:%q`\n", field, typeInfo.model, attribute.Name, attribute.Name)
		if _, selector := lookup.Selectors[attribute.Name]; selector || len(lookup.Selectors) > 0 && attribute.Name == lookup.Attribute {
			r.schemaImports["github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"] = true
			typeInfo.validators = append(typeInfo.validators, "stringvalidator.LengthAtLeast(1)")
		}
		definition, err := r.renderAttribute(attribute, typeInfo, attribute.Name)
		if err != nil {
			return nil, nil, err
		}
		fmt.Fprintf(&schema, "%q: %s,\n", attribute.Name, definition)
	}
	if err := validateAttributeNames(dataSource, attributes, false); err != nil {
		return nil, nil, err
	}
	model.WriteString("}\n")
	if lookup.Wait {
		fmt.Fprintf(&schema, "}, Blocks:map[string]schema.Block{\"timeouts\":timeouts.BlockWithOpts(ctx,timeouts.Opts{ReadDescription:%q}),", "Optional maximum time to wait for an absent exact match. Omit to read once; a positive duration bounds all pages, retries, polling, and the final GET. Waiting does not trigger integration sync.")
	}
	schema.WriteString("}}\n}\nfunc Attributes(ctx context.Context) map[string]attr.Type {\nresult := make(map[string]attr.Type)\nfor name, attribute := range Schema(ctx).Attributes { result[name] = attribute.GetType() }\n")
	schema.WriteString("return result\n}\n")
	validators, err := r.renderConstraints(schemaPath, attributes, constraints, lookup)
	if err != nil {
		return nil, nil, err
	}
	schema.WriteString(validators)
	for _, key := range sortedModelNames(r.models) {
		model.WriteString(r.models[key])
	}
	modelSource, err := renderSource(name, r.modelImports, model.String())
	if err != nil {
		return nil, nil, err
	}
	schemaSource, err := renderSource(name, r.schemaImports, schema.String())
	if err != nil {
		return nil, nil, err
	}
	return modelSource, schemaSource, nil
}

func validateAttributeNames(dataSource bool, attributes []catalog.CompiledAttribute, nested bool) error {
	var diagnostics diag.Diagnostics
	if dataSource {
		schema := datasourceschema.Schema{Attributes: map[string]datasourceschema.Attribute{}}
		for _, attribute := range attributes {
			schema.Attributes[attribute.Name] = datasourceschema.StringAttribute{Computed: true}
		}
		if nested {
			schema.Attributes = map[string]datasourceschema.Attribute{"object": datasourceschema.SingleNestedAttribute{Computed: true, Attributes: schema.Attributes}}
		}
		diagnostics = schema.ValidateImplementation(context.Background())
	} else {
		schema := resourceschema.Schema{Attributes: map[string]resourceschema.Attribute{}}
		for _, attribute := range attributes {
			schema.Attributes[attribute.Name] = resourceschema.StringAttribute{Computed: true}
		}
		if nested {
			schema.Attributes = map[string]resourceschema.Attribute{"object": resourceschema.SingleNestedAttribute{Computed: true, Attributes: schema.Attributes}}
		}
		diagnostics = schema.ValidateImplementation(context.Background())
	}
	if !diagnostics.HasError() {
		return nil
	}
	var errors []string
	for _, diagnostic := range diagnostics.Errors() {
		errors = append(errors, diagnostic.Summary()+": "+diagnostic.Detail())
	}
	sort.Strings(errors)
	return fmt.Errorf("invalid Terraform attribute names: %s", strings.Join(errors, "; "))
}

func uniqueField(seen map[string]string, field, original string) error {
	if field == "" || !token.IsIdentifier(field) {
		return fmt.Errorf("%s: cannot generate a Go field name", original)
	}
	if previous, exists := seen[field]; exists {
		return fmt.Errorf("%s: Go field name collides with %q", original, previous)
	}
	seen[field] = original
	return nil
}

func (r *schemaRenderer) renderType(t *catalog.TerraformType, modelName, path string, computed bool, collection string, overrides map[string]catalog.CompiledFieldOverride, writes writeShapes) (renderedType, error) {
	if t == nil {
		return renderedType{}, fmt.Errorf("%s: missing Terraform type", path)
	}
	if (r.active[t] || t.Schema != nil && r.activeSchemas[t.Schema]) && len(overrides) == 0 {
		return renderedType{}, fmt.Errorf("%s: dynamic or recursive schema requires an explicit supported projection", path)
	}
	originalType, previousType := t, r.active[t]
	r.active[t] = true
	defer func() { r.active[originalType] = previousType }()
	if t.Schema != nil {
		schema, previous := t.Schema, r.activeSchemas[t.Schema]
		r.activeSchemas[t.Schema] = true
		defer func() { r.activeSchemas[schema] = previous }()
	}
	var err error
	t, err = staticProjectionWithFields(t, overrides)
	if err != nil {
		return renderedType{}, fmt.Errorf("%s: %w", path, err)
	}
	primitives := map[string]string{"string": "String", "boolean": "Bool", "integer": "Int64", "number": "Number"}
	if primitive, ok := primitives[t.Kind]; ok {
		r.modelImports[frameworkImport+"types"] = true
		return renderedType{model: "types." + primitive, typeExpr: "types." + primitive + "Type", attribute: primitive + "Attribute", category: primitive}, nil
	}
	if t.Kind == "object" && t.AdditionalProperties == nil {
		variants, err := objectVariantGroups(t.Schema)
		if err != nil {
			return renderedType{}, fmt.Errorf("%s: %w", path, err)
		}
		r.modelImports[customfieldImport] = true
		r.schemaImports[customfieldImport] = true
		var model, children strings.Builder
		fmt.Fprintf(&model, "type %s struct {\n", modelName)
		children.WriteString("map[string]schema.Attribute{\n")
		seen := map[string]string{}
		var renderedProperties []renderedProperty
		var nestedAttributes []catalog.CompiledAttribute
		var requiredConfiguration []string
		properties := append([]catalog.Property(nil), t.Properties...)
		sort.Slice(properties, func(i, j int) bool { return properties[i].Name < properties[j].Name })
		for _, property := range properties {
			override := overrides[property.Name]
			childWrites, required, err := writes.property(property.Name, overrides)
			if err != nil {
				return renderedType{}, fmt.Errorf("%s.%s: %w", path, property.Name, err)
			}
			if override.Exclude {
				if property.Required || required {
					return renderedType{}, fmt.Errorf("%s.%s: required API fields cannot be excluded", path, property.Name)
				}
				for _, group := range variants {
					if slices.Contains(group, property.Name) {
						return renderedType{}, fmt.Errorf("%s.%s: oneOf variant members cannot be excluded", path, property.Name)
					}
				}
				continue
			}
			tfName := override.TerraformName(property.Name)
			field := GoName(tfName)
			nestedAttributes = append(nestedAttributes, catalog.CompiledAttribute{Name: tfName})
			if err := uniqueField(seen, field, path+"."+property.Name); err != nil {
				return renderedType{}, err
			}
			mode := "optional"
			if computed || writes.known && len(childWrites.create)+len(childWrites.update) == 0 {
				mode = "computed"
			} else if writes.known && required {
				mode = "required"
			} else if !writes.known {
				propertySchema, err := effectiveTypeSchema(property.Type)
				if err != nil {
					return renderedType{}, fmt.Errorf("%s.%s: %w", path, tfName, err)
				}
				if propertySchema != nil && propertySchema.ReadOnly {
					mode = "computed"
				} else if property.Required {
					mode = "required"
				}
			}
			for _, group := range variants {
				if slices.Contains(group, property.Name) && (override.Mode != "" || len(override.Default) > 0) {
					return renderedType{}, fmt.Errorf("%s.%s: oneOf variant members cannot override mode or default; configure defaults inside the selected variant", path, tfName)
				}
			}
			if override.Mode != "" {
				if override.Mode == "computed" && mode != "computed" {
					return renderedType{}, fmt.Errorf("%s.%s: writable nested fields cannot become computed without an explicit request projection", path, tfName)
				}
				if override.Mode == "optional_computed" && !override.RequireConfiguration && (len(override.Default) == 0 || bytes.Equal(bytes.TrimSpace(override.Default), []byte("null"))) {
					return renderedType{}, fmt.Errorf("%s.%s: nested optional_computed fields require an explicit non-null default", path, tfName)
				}
				if mode == "computed" && override.Mode != "computed" {
					return renderedType{}, fmt.Errorf("%s.%s: read-only field cannot be configurable", path, tfName)
				}
				if mode == "required" && override.Mode != "required" && len(override.Default) == 0 && !override.RequireConfiguration {
					return renderedType{}, fmt.Errorf("%s.%s: required API input needs a required attribute or a validated default", path, tfName)
				}
				mode = override.Mode
			}
			if override.RequireConfiguration {
				if mode != "optional_computed" || len(override.Default) > 0 || r.dataSource {
					return renderedType{}, fmt.Errorf("%s.%s: require_configuration requires an optional computed resource field without a default", path, tfName)
				}
				requiredConfiguration = append(requiredConfiguration, "path.MatchRelative().AtName("+strconv.Quote(tfName)+")")
			}
			nested, err := r.renderType(property.Type, modelName+field, path+"."+tfName, mode == "computed", override.Collection, override.Fields, childWrites)
			if err != nil {
				return renderedType{}, err
			}
			if mode != "computed" {
				for _, group := range variants {
					if group[0] != property.Name {
						continue
					}
					packageName := strings.ToLower(nested.category) + "validator"
					r.schemaImports["github.com/hashicorp/terraform-plugin-framework-validators/"+packageName] = true
					r.schemaImports[frameworkImport+"path"] = true
					var expressions []string
					for _, name := range group[1:] {
						expressions = append(expressions, "path.MatchRelative().AtParent().AtName("+strconv.Quote(overrides[name].TerraformName(name))+")")
					}
					nested.validators = append(nested.validators, packageName+".ExactlyOneOf("+strings.Join(expressions, ",")+")")
				}
			}
			fmt.Fprintf(&model, "%s %s `tfsdk:%q json:%q`\n", field, nested.model, tfName, property.Name)
			renderedProperties = append(renderedProperties, renderedProperty{name: property.Name, field: field, typeInfo: nested})
			definition, err := r.renderAttribute(catalog.CompiledAttribute{Name: tfName, Mode: mode, Default: override.Default, AllowedValues: override.AllowedValues, Minimum: override.Minimum, Type: property.Type}, nested, path+"."+tfName)
			if err != nil {
				return renderedType{}, err
			}
			fmt.Fprintf(&children, "%q: %s,\n", tfName, definition)
		}
		if err := validateAttributeNames(r.dataSource, nestedAttributes, true); err != nil {
			return renderedType{}, fmt.Errorf("%s: %w", path, err)
		}
		model.WriteString("}\n")
		children.WriteString("}")
		if _, exists := r.models[modelName]; exists {
			return renderedType{}, fmt.Errorf("%s: nested model name %s is ambiguous", path, modelName)
		}
		r.models[modelName] = model.String()
		typeExpr := fmt.Sprintf("customfield.NewNestedObjectType[%s](ctx)", modelName)
		result := renderedType{model: "customfield.NestedObject[" + modelName + "]", typeExpr: typeExpr, attribute: "SingleNestedAttribute", category: "Object", objectModel: modelName, children: children.String(), properties: renderedProperties, parts: []string{"Attributes: " + children.String(), "CustomType: " + typeExpr}}
		if len(requiredConfiguration) > 0 {
			r.schemaImports["github.com/hashicorp/terraform-plugin-framework-validators/objectvalidator"] = true
			r.schemaImports[frameworkImport+"path"] = true
			result.validators = append(result.validators, "objectvalidator.AlsoRequires("+strings.Join(requiredConfiguration, ",")+")")
		}
		return result, nil
	}
	var element *catalog.TerraformType
	category := "List"
	switch t.Kind {
	case "array":
		element = t.Items
		if collection == "set" {
			category = "Set"
		} else if collection != "" && collection != "list" {
			return renderedType{}, fmt.Errorf("%s: unsupported collection %q", path, collection)
		}
	case "object":
		if len(t.Properties) != 0 {
			return renderedType{}, fmt.Errorf("%s: mixed fixed properties and additional properties require an explicit supported projection", path)
		}
		element, category = t.AdditionalProperties, "Map"
	default:
		return renderedType{}, fmt.Errorf("%s: unsupported Terraform kind %q", path, t.Kind)
	}
	child, err := r.renderType(element, modelName+"Item", path+"[]", computed, "", overrides, writes.element(category == "Map"))
	if err != nil {
		return renderedType{}, err
	}
	r.modelImports[customfieldImport] = true
	r.schemaImports[customfieldImport] = true
	typeExpr := fmt.Sprintf("customfield.New%sType[%s](ctx)", category, child.model)
	result := renderedType{model: fmt.Sprintf("customfield.%s[%s]", category, child.model), typeExpr: typeExpr, attribute: category + "Attribute", category: category, element: &child, parts: []string{"ElementType: " + child.typeExpr, "CustomType: " + typeExpr}}
	if strings.Contains(child.typeExpr, "types.") || strings.Contains(child.model, "types.") {
		r.schemaImports[frameworkImport+"types"] = true
	}
	if child.objectModel != "" {
		result.attribute = category + "NestedAttribute"
		object := "NestedObject: schema.NestedAttributeObject{Attributes: " + child.children + ", CustomType: " + child.typeExpr
		if len(child.validators) > 0 {
			r.schemaImports[frameworkImport+"schema/validator"] = true
			object += ", Validators: []validator.Object{" + strings.Join(child.validators, ",") + "}"
		}
		result.parts = []string{object + "}", "CustomType: " + typeExpr}
	}
	return result, nil
}

func (w writeShapes) property(name string, overrides map[string]catalog.CompiledFieldOverride) (writeShapes, bool, error) {
	child := writeShapes{known: w.known}
	required := false
	for _, shape := range w.create {
		if shape == nil {
			continue
		}
		var err error
		shape, err = staticProjectionWithFields(shape, overrides)
		if err != nil {
			return child, false, err
		}
		for _, property := range shape.Properties {
			if property.Name == name {
				metadata, err := effectiveTypeSchema(property.Type)
				if err != nil {
					return child, false, err
				}
				if metadata != nil && metadata.ReadOnly {
					continue
				}
				child.create = append(child.create, property.Type)
				required = required || property.Required
			}
		}
	}
	for _, shape := range w.update {
		if shape == nil {
			continue
		}
		var err error
		shape, err = staticProjectionWithFields(shape, overrides)
		if err != nil {
			return child, false, err
		}
		for _, property := range shape.Properties {
			if property.Name == name {
				metadata, err := effectiveTypeSchema(property.Type)
				if err != nil {
					return child, false, err
				}
				if metadata != nil && metadata.ReadOnly {
					continue
				}
				child.update = append(child.update, property.Type)
			}
		}
	}
	return child, required, nil
}

func effectiveTypeSchema(value *catalog.TerraformType) (*openapi3.Schema, error) {
	if value == nil || value.Schema == nil {
		return nil, nil
	}
	return catalog.EffectiveSchema(value.Schema)
}

func (w writeShapes) element(isMap bool) writeShapes {
	child := writeShapes{known: w.known}
	for i, shapes := range [][]*catalog.TerraformType{w.create, w.update} {
		for _, shape := range shapes {
			if shape == nil {
				continue
			}
			element := shape.Items
			if isMap {
				element = shape.AdditionalProperties
			}
			if i == 0 {
				child.create = append(child.create, element)
			} else {
				child.update = append(child.update, element)
			}
		}
	}
	return child
}

func (r *schemaRenderer) renderAttribute(attribute catalog.CompiledAttribute, t renderedType, path string) (string, error) {
	metadata, err := effectiveTypeSchema(attribute.Type)
	if err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	parts := append([]string(nil), t.parts...)
	switch attribute.Mode {
	case "required":
		parts = append(parts, "Required: true")
	case "optional":
		parts = append(parts, "Optional: true")
	case "computed":
		parts = append(parts, "Computed: true")
	case "optional_computed":
		parts = append(parts, "Optional: true", "Computed: true")
	default:
		return "", fmt.Errorf("%s: unsupported attribute mode %q", path, attribute.Mode)
	}
	if attribute.Sensitive {
		parts = append(parts, "Sensitive: true")
	}
	if metadata != nil && metadata.Description != "" {
		parts = append(parts, "MarkdownDescription: "+strconv.Quote(metadata.Description))
	} else if path == r.identity {
		// tfplugindocs otherwise labels an undocumented top-level ID as read-only.
		parts = append(parts, "MarkdownDescription: "+strconv.Quote(r.identityDescription))
	}
	if t.category == "Int64" && metadata != nil && metadata.Format == "int32" {
		r.schemaImports["github.com/hashicorp/terraform-plugin-framework-validators/int64validator"] = true
		t.validators = append(t.validators, "int64validator.Between(-2147483648, 2147483647)")
	}
	if len(attribute.AllowedValues) > 0 {
		if t.category != "String" || attribute.Mode == "computed" {
			return "", fmt.Errorf("%s: allowed_values require a configurable string", path)
		}
		r.schemaImports["github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"] = true
		var values []string
		for _, value := range attribute.AllowedValues {
			values = append(values, strconv.Quote(value))
		}
		t.validators = append(t.validators, "stringvalidator.OneOf("+strings.Join(values, ",")+")")
	}
	if attribute.Pattern != "" {
		if t.category != "String" || attribute.Mode == "computed" {
			return "", fmt.Errorf("%s: pattern requires a configurable string", path)
		}
		if _, err := regexp.Compile(attribute.Pattern); err != nil {
			return "", fmt.Errorf("%s: invalid pattern: %w", path, err)
		}
		r.schemaImports["regexp"] = true
		r.schemaImports["github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"] = true
		t.validators = append(t.validators, fmt.Sprintf("stringvalidator.RegexMatches(regexp.MustCompile(%q), %q)", attribute.Pattern, "must match "+attribute.Pattern))
	}
	if attribute.Minimum != nil {
		if t.category != "Int64" || attribute.Mode == "computed" {
			return "", fmt.Errorf("%s: minimum requires a configurable integer", path)
		}
		r.schemaImports["github.com/hashicorp/terraform-plugin-framework-validators/int64validator"] = true
		t.validators = append(t.validators, fmt.Sprintf("int64validator.AtLeast(%d)", *attribute.Minimum))
	}
	if len(t.validators) > 0 {
		r.schemaImports[frameworkImport+"schema/validator"] = true
		parts = append(parts, "Validators: []validator."+t.category+"{"+strings.Join(t.validators, ",")+"}")
	}
	var modifiers []string
	modifier := strings.ToLower(t.category) + "planmodifier"
	if attribute.UseStateForUnknown {
		if r.dataSource || attribute.Mode != "computed" && attribute.Mode != "optional_computed" || len(attribute.Default) != 0 {
			return "", fmt.Errorf("%s: use_state_for_unknown requires a computed or optional computed resource field without a default", path)
		}
		modifiers = append(modifiers, modifier+".UseStateForUnknown()")
	}
	if attribute.RequiresReplace {
		if r.dataSource || attribute.Mode == "computed" {
			return "", fmt.Errorf("%s: replacement requires a configurable resource attribute", path)
		}
		function := "RequiresReplace"
		if attribute.Mode == "optional_computed" {
			function = "RequiresReplaceIfConfigured"
		}
		modifiers = append(modifiers, modifier+"."+function+"()")
	}
	if len(modifiers) > 0 {
		r.schemaImports[frameworkImport+"resource/schema/planmodifier"] = true
		r.schemaImports[frameworkImport+"resource/schema/"+modifier] = true
		parts = append(parts, fmt.Sprintf("PlanModifiers: []planmodifier.%s{%s}", t.category, strings.Join(modifiers, ",")))
	}
	if len(attribute.Default) != 0 {
		if r.dataSource || attribute.Mode != "optional_computed" {
			return "", fmt.Errorf("%s: defaults require an optional computed resource attribute", path)
		}
		value, err := r.renderDefault(attribute.Default, t, path)
		if err != nil {
			return "", err
		}
		parts = append(parts, "Default: "+value)
	}
	return "schema." + t.attribute + "{" + strings.Join(parts, ",\n") + "}", nil
}

func (r *schemaRenderer) renderDefault(raw json.RawMessage, t renderedType, path string) (string, error) {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return "", fmt.Errorf("%s: invalid compiled default: %w", path, err)
	}
	defaultPackage := strings.ToLower(t.category) + "default"
	r.schemaImports[frameworkImport+"resource/schema/"+defaultPackage] = true
	switch t.category {
	case "String":
		text, ok := value.(string)
		if ok {
			return "stringdefault.StaticString(" + strconv.Quote(text) + ")", nil
		}
	case "Bool":
		boolean, ok := value.(bool)
		if ok {
			return fmt.Sprintf("booldefault.StaticBool(%t)", boolean), nil
		}
	case "Int64":
		number, ok := value.(json.Number)
		if ok {
			integer, err := integerLiteral(number)
			if err == nil {
				return fmt.Sprintf("int64default.StaticInt64(%d)", integer), nil
			}
		}
	case "Number":
		if number, ok := value.(json.Number); ok {
			expression, err := r.numberLiteral(number.String())
			if err == nil {
				return "numberdefault.StaticBigFloat(" + expression + ")", nil
			}
		}
	case "Object", "List", "Set", "Map":
		expression, err := r.defaultValue(value, t, path)
		if err != nil {
			return "", err
		}
		return defaultPackage + ".StaticValue(" + expression + "." + t.category + "Value)", nil
	}
	return "", fmt.Errorf("%s: %s default requires an explicit supported projection", path, t.category)
}

func (r *schemaRenderer) numberLiteral(value string) (string, error) {
	if _, err := typehelpers.NewNumberValueFromString(value); err != nil {
		return "", err
	}
	r.schemaImports[typeHelpersImport] = true
	return fmt.Sprintf("typehelpers.NewNumberValueFromStringUnsafe(%q).ValueBigFloat()", value), nil
}

func (r *schemaRenderer) defaultValue(value any, t renderedType, path string) (string, error) {
	if t.category == "String" || t.category == "Bool" || t.category == "Int64" || t.category == "Number" {
		r.schemaImports[frameworkImport+"types"] = true
	}
	if value == nil {
		switch t.category {
		case "String", "Bool", "Int64", "Number":
			return "types." + t.category + "Null()", nil
		case "Object":
			return "customfield.NullObject[" + t.objectModel + "](ctx)", nil
		default:
			return "customfield.Null" + t.category + "[" + t.element.model + "](ctx)", nil
		}
	}
	switch t.category {
	case "String":
		if v, ok := value.(string); ok {
			return "types.StringValue(" + strconv.Quote(v) + ")", nil
		}
	case "Bool":
		if v, ok := value.(bool); ok {
			return fmt.Sprintf("types.BoolValue(%t)", v), nil
		}
	case "Int64":
		if v, ok := value.(json.Number); ok {
			if n, err := integerLiteral(v); err == nil {
				return fmt.Sprintf("types.Int64Value(%d)", n), nil
			}
		}
	case "Number":
		if v, ok := value.(json.Number); ok {
			expression, err := r.numberLiteral(v.String())
			if err == nil {
				return "types.NumberValue(" + expression + ")", nil
			}
		}
	case "Object":
		if object, ok := value.(map[string]any); ok {
			var fields []string
			known := map[string]bool{}
			for _, property := range t.properties {
				known[property.name] = true
				v, exists := object[property.name]
				if !exists {
					continue
				}
				expression, err := r.defaultValue(v, property.typeInfo, path+"."+property.name)
				if err != nil {
					return "", err
				}
				fields = append(fields, property.field+": "+expression)
			}
			for name := range object {
				if !known[name] {
					return "", fmt.Errorf("%s: default contains unknown property %q", path, name)
				}
			}
			return "customfield.NewObjectMust(ctx, &" + t.objectModel + "{" + strings.Join(fields, ",") + "})", nil
		}
	case "List", "Set":
		if items, ok := value.([]any); ok {
			r.schemaImports[frameworkImport+"attr"] = true
			var values []string
			for i, v := range items {
				expression, err := r.defaultValue(v, *t.element, fmt.Sprintf("%s[%d]", path, i))
				if err != nil {
					return "", err
				}
				values = append(values, expression)
			}
			return "customfield.New" + t.category + "Must[" + t.element.model + "](ctx, []attr.Value{" + strings.Join(values, ",") + "})", nil
		}
	case "Map":
		if entries, ok := value.(map[string]any); ok {
			var values []string
			for _, key := range sortedModelNames(entries) {
				expression, err := r.defaultValue(entries[key], *t.element, path+"["+strconv.Quote(key)+"]")
				if err != nil {
					return "", err
				}
				values = append(values, strconv.Quote(key)+": "+expression)
			}
			return "customfield.NewMapMust[" + t.element.model + "](ctx, map[string]" + t.element.model + "{" + strings.Join(values, ",") + "})", nil
		}
	}
	return "", fmt.Errorf("%s: default cannot be represented as %s", path, t.category)
}

func integerLiteral(number json.Number) (int64, error) {
	var value types.Int64
	if err := apijson.DecodeValue(json.RawMessage(number.String()), &value); err != nil {
		return 0, err
	}
	return value.ValueInt64(), nil
}

func (r *schemaRenderer) renderConstraints(kind string, attributes []catalog.CompiledAttribute, constraints []catalog.Constraint, lookups ...catalog.Lookup) (string, error) {
	var code strings.Builder
	fmt.Fprintf(&code, "func ConfigValidators(ctx context.Context) []%s.ConfigValidator { return []%s.ConfigValidator{\n", kind, kind)
	if len(constraints) != 0 {
		r.schemaImports["github.com/hashicorp/terraform-plugin-framework-validators/"+kind+"validator"] = true
		r.schemaImports[frameworkImport+"path"] = true
	}
	known := map[string]bool{}
	for _, attribute := range attributes {
		known[attribute.Name] = attribute.Mode != "computed"
	}
	for _, constraint := range constraints {
		method, names := "ExactlyOneOf", constraint.ExactlyOneOf
		if len(constraint.AtLeastOneOf) > 0 {
			method, names = "AtLeastOneOf", constraint.AtLeastOneOf
			if len(constraint.ExactlyOneOf) > 0 {
				return "", fmt.Errorf("declare exactly one constraint kind")
			}
		}
		if len(names) < 2 {
			return "", fmt.Errorf("%s requires at least two attributes", method)
		}
		var expressions []string
		seen := map[string]bool{}
		for _, name := range names {
			if !known[name] || seen[name] {
				return "", fmt.Errorf("%s references an unavailable or duplicate configurable attribute %q", method, name)
			}
			seen[name] = true
			expressions = append(expressions, "path.MatchRoot("+strconv.Quote(name)+")")
		}
		fmt.Fprintf(&code, "%svalidator.%s(%s),\n", kind, method, strings.Join(expressions, ","))
	}
	if len(lookups) > 0 && len(lookups[0].Selectors) > 0 {
		lookup := lookups[0]
		if kind != "datasource" || len(lookup.Required) == 0 {
			return "", fmt.Errorf("selector lookup requires a data source and required selectors")
		}
		r.schemaImports["github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"] = true
		r.schemaImports[frameworkImport+"path"] = true
		fmt.Fprintf(&code, "datasourcevalidator.ExactlyOneOf(path.MatchRoot(%q),path.MatchRoot(%q)),\n", lookup.Attribute, lookup.Required[0])
		if len(lookup.Required) > 1 {
			var expressions []string
			for _, name := range lookup.Required {
				expressions = append(expressions, "path.MatchRoot("+strconv.Quote(name)+")")
			}
			fmt.Fprintf(&code, "datasourcevalidator.RequiredTogether(%s),\n", strings.Join(expressions, ","))
		}
		for _, name := range sortedModelNames(lookup.Selectors) {
			fmt.Fprintf(&code, "datasourcevalidator.Conflicting(path.MatchRoot(%q),path.MatchRoot(%q)),\n", lookup.Attribute, name)
		}
	}
	code.WriteString("}}\n")
	return code.String(), nil
}

func renderSource(name string, imports map[string]bool, body string) ([]byte, error) {
	var source strings.Builder
	source.WriteString("package " + name + "\n\n")
	if len(imports) != 0 {
		source.WriteString("import (\n")
		for _, path := range sortedModelNames(imports) {
			if path == typeHelpersImport {
				fmt.Fprint(&source, "typehelpers ")
			}
			fmt.Fprintf(&source, "%q\n", path)
		}
		source.WriteString(")\n")
	}
	source.WriteString(body)
	formatted, err := format.Source([]byte(source.String()))
	if err != nil {
		return nil, fmt.Errorf("format generated %s source: %w", name, err)
	}
	return formatted, nil
}

func sortedModelNames[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
