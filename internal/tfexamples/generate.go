package tfexamples

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/ServalHQ/terraform-provider-serval/internal/catalog"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/zclconf/go-cty/cty"
	ctyjson "github.com/zclconf/go-cty/cty/json"
)

const exampleID = "00000000-0000-4000-8000-000000000001"

type entry struct {
	name           string
	dataSource     bool
	attributes     []catalog.CompiledAttribute
	example        catalog.CompiledExample
	constraints    []catalog.Constraint
	lookup         string
	imports        []string
	importOptional []string
}

func Generate(ctx context.Context, compiled *catalog.Catalog, server tfprotov6.ProviderServer) (map[string][]byte, error) {
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		return nil, err
	}
	if err := diagnosticsError(schemas.Diagnostics); err != nil {
		return nil, err
	}
	var entries []entry
	for _, resource := range compiled.Resources {
		entries = append(entries, entry{name: resource.Name, attributes: resource.Attributes, example: resource.Example, constraints: resource.Constraints, imports: resource.Identity.Import, importOptional: resource.Identity.ImportOptional})
	}
	for _, source := range compiled.DataSources {
		lookup := ""
		if source.Lookup.Mode == "id" {
			lookup = source.Lookup.Attribute
		}
		for name := range source.Lookup.Selectors {
			if _, configured := source.Example.Values[name]; configured {
				lookup = ""
				break
			}
		}
		entries = append(entries, entry{name: source.Name, dataSource: true, attributes: source.Attributes, example: source.Example, lookup: lookup})
	}
	files := map[string][]byte{}
	for _, item := range entries {
		kind, filename := "resources", "resource.tf"
		schema := schemas.ResourceSchemas["serval_"+item.name]
		if item.dataSource {
			kind, filename = "data-sources", "data-source.tf"
			schema = schemas.DataSourceSchemas["serval_"+item.name]
		}
		if schema == nil || schema.Block == nil {
			return nil, fmt.Errorf("%s.%s: generated attribute schema is required", kind, item.name)
		}
		for _, block := range schema.Block.BlockTypes {
			if !item.dataSource || block.TypeName != "timeouts" || block.MinItems != 0 {
				return nil, fmt.Errorf("%s.%s: unsupported example block %q", kind, item.name, block.TypeName)
			}
		}
		values := make(map[string]json.RawMessage, len(item.example.Values))
		for name, value := range item.example.Values {
			values[name] = value
		}
		if item.lookup != "" && values[item.lookup] == nil {
			values[item.lookup], _ = json.Marshal(exampleID)
		}
		for _, constraint := range item.constraints {
			selected := false
			for _, name := range constraint.ExactlyOneOf {
				selected = selected || values[name] != nil
			}
			if !selected && len(constraint.ExactlyOneOf) > 0 {
				name := constraint.ExactlyOneOf[0]
				for _, attribute := range schema.Block.Attributes {
					if attribute.Name == name {
						values[name], err = sample(attribute, fieldMetadata(item.attributes, name))
						if err != nil {
							return nil, fmt.Errorf("%s.%s.%s: %w", kind, item.name, name, err)
						}
					}
				}
			}
		}
		values, err = object(schema.Block.Attributes, item.attributes, values)
		if err == nil {
			err = validate(ctx, server, item, values)
		}
		if err != nil {
			return nil, fmt.Errorf("%s.%s.example: %w; set example.values in terraform.yaml", kind, item.name, err)
		}
		file := hclwrite.NewEmptyFile()
		blockType := "resource"
		if item.dataSource {
			blockType = "data"
		}
		block := file.Body().AppendNewBlock(blockType, []string{"serval_" + item.name, "example_" + item.name})
		for _, name := range keys(values) {
			var value ctyjson.SimpleJSONValue
			if err := value.UnmarshalJSON(values[name]); err != nil {
				return nil, err
			}
			tokens, err := valueTokens(value.Value)
			if err != nil {
				return nil, err
			}
			block.Body().SetAttributeRaw(name, tokens)
		}
		path := filepath.Join(kind, "serval_"+item.name)
		files[filepath.Join(path, filename)] = append([]byte("# Generated from terraform.yaml and the provider schema. DO NOT EDIT.\n"), file.Bytes()...)
		if !item.dataSource {
			identity, err := importExample(item.imports, values)
			if err != nil {
				return nil, fmt.Errorf("%s.%s.import: %w", kind, item.name, err)
			}
			for _, name := range item.importOptional {
				if value, ok := values[name]; ok && string(value) != "null" {
					var option bool
					if err := json.Unmarshal(value, &option); err != nil {
						return nil, fmt.Errorf("%s.%s.import.%s: %w", kind, item.name, name, err)
					}
					identity += "/" + strconv.FormatBool(option)
				}
			}
			files[filepath.Join(path, "import.sh")] = []byte(fmt.Sprintf("# Generated from terraform.yaml. DO NOT EDIT.\nterraform import serval_%s.example_%s '%s'\n", item.name, item.name, identity))
		}
	}
	return files, nil
}

func importExample(fields []string, values map[string]json.RawMessage) (string, error) {
	segments := make([]string, len(fields))
	for i, field := range fields {
		value := exampleID
		if raw, exists := values[field]; exists {
			var configured string
			if err := json.Unmarshal(raw, &configured); err != nil || configured == "" {
				return "", fmt.Errorf("import attribute %q needs a nonempty string example", field)
			}
			value = configured
		}
		segments[i] = url.PathEscape(value)
	}
	return strings.Join(segments, "/"), nil
}

func valueTokens(value cty.Value) (hclwrite.Tokens, error) {
	if value.Type() != cty.String || !strings.Contains(value.AsString(), "\n") {
		return hclwrite.TokensForValue(value), nil
	}
	text := value.AsString()
	if !strings.HasSuffix(text, "\n") {
		return hclwrite.TokensForValue(value), nil
	}
	delimiter := "EOT"
	for {
		collision := false
		for _, line := range strings.Split(text, "\n") {
			collision = collision || strings.TrimSpace(line) == delimiter
		}
		if !collision {
			break
		}
		delimiter += "_"
	}
	text = strings.NewReplacer("${", "$${", "%{", "%%{").Replace(text)
	file, diagnostics := hclwrite.ParseConfig([]byte("value = <<"+delimiter+"\n"+text+delimiter+"\n"), "example.tf", hcl.InitialPos)
	if diagnostics.HasErrors() {
		return nil, fmt.Errorf("render multiline example: %s", diagnostics.Error())
	}
	return file.Body().GetAttribute("value").Expr().BuildTokens(nil), nil
}

func object(attributes []*tfprotov6.SchemaAttribute, metadata []catalog.CompiledAttribute, values map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	result := map[string]json.RawMessage{}
	known := map[string]*tfprotov6.SchemaAttribute{}
	for _, attribute := range attributes {
		known[attribute.Name] = attribute
	}
	for name := range values {
		attribute := known[name]
		if attribute == nil || !attribute.Required && !attribute.Optional {
			return nil, fmt.Errorf("%s is not configurable", name)
		}
	}
	for _, attribute := range attributes {
		value, exists := values[attribute.Name]
		if !exists && !attribute.Required {
			continue
		}
		field := fieldMetadata(metadata, attribute.Name)
		var err error
		if !exists {
			value, err = sample(attribute, field)
		} else if attribute.NestedType != nil {
			value, err = nested(attribute.NestedType, field, value)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", attribute.Name, err)
		}
		result[attribute.Name] = value
	}
	return result, nil
}

func nested(schema *tfprotov6.SchemaObject, field catalog.CompiledAttribute, value json.RawMessage) (json.RawMessage, error) {
	if string(value) == "null" {
		return value, nil
	}
	children, err := childMetadata(field)
	if err != nil {
		return nil, err
	}
	convert := func(data json.RawMessage) (json.RawMessage, error) {
		var values map[string]json.RawMessage
		if err := json.Unmarshal(data, &values); err != nil {
			return nil, err
		}
		result, err := object(schema.Attributes, children, values)
		if err != nil {
			return nil, err
		}
		return json.Marshal(result)
	}
	switch schema.Nesting {
	case tfprotov6.SchemaObjectNestingModeSingle:
		return convert(value)
	case tfprotov6.SchemaObjectNestingModeList, tfprotov6.SchemaObjectNestingModeSet:
		var values []json.RawMessage
		if err := json.Unmarshal(value, &values); err != nil {
			return nil, err
		}
		for index := range values {
			values[index], err = convert(values[index])
			if err != nil {
				return nil, fmt.Errorf("[%d]: %w", index, err)
			}
		}
		return json.Marshal(values)
	case tfprotov6.SchemaObjectNestingModeMap:
		var values map[string]json.RawMessage
		if err := json.Unmarshal(value, &values); err != nil {
			return nil, err
		}
		for _, name := range keys(values) {
			values[name], err = convert(values[name])
			if err != nil {
				return nil, fmt.Errorf("[%s]: %w", name, err)
			}
		}
		return json.Marshal(values)
	default:
		return nil, fmt.Errorf("unsupported object nesting %s", schema.Nesting)
	}
}

func sample(attribute *tfprotov6.SchemaAttribute, field catalog.CompiledAttribute) (json.RawMessage, error) {
	var value any
	switch {
	case len(field.AllowedValues) > 0:
		value = field.AllowedValues[0]
	case field.Default != nil:
		return field.Default, nil
	case field.Reference != nil:
		if attribute.ValueType().Is(tftypes.String) {
			value = exampleID
		}
	}
	if value == nil && attribute.NestedType == nil && field.Type != nil && field.Type.Schema != nil {
		schema, err := catalog.EffectiveSchema(field.Type.Schema)
		if err != nil {
			return nil, err
		}
		for _, metadata := range []*openapi3.Schema{field.Type.Schema, schema} {
			switch {
			case metadata.Example != nil:
				value = metadata.Example
			case len(metadata.Examples) > 0:
				value = metadata.Examples[0]
			case metadata.Default != nil:
				value = metadata.Default
			case len(metadata.Enum) > 0:
				value = metadata.Enum[0]
			}
			if value != nil {
				break
			}
		}
	}
	if value == nil {
		var err error
		value, err = placeholder(attribute.ValueType())
		if err != nil {
			return nil, err
		}
		if attribute.NestedType != nil {
			switch attribute.NestedType.Nesting {
			case tfprotov6.SchemaObjectNestingModeSingle:
				value = map[string]any{}
			case tfprotov6.SchemaObjectNestingModeList, tfprotov6.SchemaObjectNestingModeSet:
				value = []any{map[string]any{}}
			case tfprotov6.SchemaObjectNestingModeMap:
				value = map[string]any{"example": map[string]any{}}
			}
		}
		if attribute.ValueType().Is(tftypes.Number) && field.Minimum != nil {
			value = *field.Minimum
		}
	}
	data, err := json.Marshal(value)
	if err == nil && attribute.NestedType != nil {
		return nested(attribute.NestedType, field, data)
	}
	return data, err
}

func placeholder(kind tftypes.Type) (any, error) {
	switch {
	case kind.Is(tftypes.String):
		return "example", nil
	case kind.Is(tftypes.Bool):
		return true, nil
	case kind.Is(tftypes.Number):
		return 1, nil
	}
	switch kind := kind.(type) {
	case tftypes.List:
		value, err := placeholder(kind.ElementType)
		return []any{value}, err
	case tftypes.Set:
		value, err := placeholder(kind.ElementType)
		return []any{value}, err
	case tftypes.Map:
		value, err := placeholder(kind.ElementType)
		return map[string]any{"example": value}, err
	case tftypes.Object:
		return map[string]any{}, nil
	default:
		return nil, fmt.Errorf("unsupported example type %s", kind)
	}
}

func fieldMetadata(attributes []catalog.CompiledAttribute, name string) catalog.CompiledAttribute {
	for _, attribute := range attributes {
		if attribute.Name == name {
			return attribute
		}
	}
	return catalog.CompiledAttribute{}
}

func childMetadata(field catalog.CompiledAttribute) ([]catalog.CompiledAttribute, error) {
	kind := field.Type
	if kind == nil {
		return nil, nil
	}
	if kind.Kind == "array" {
		kind = kind.Items
	}
	if kind.Kind == "dynamic" {
		var err error
		kind, err = catalog.ObjectProjection(kind.Schema)
		if err != nil {
			return nil, err
		}
	}
	if kind.AdditionalProperties != nil {
		kind = kind.AdditionalProperties
	}
	var result []catalog.CompiledAttribute
	for _, property := range kind.Properties {
		override := field.Fields[property.Name]
		result = append(result, catalog.CompiledAttribute{Name: override.TerraformName(property.Name), Type: property.Type, Fields: override.Fields, Default: override.Default, Reference: override.Reference, AllowedValues: override.AllowedValues, Minimum: override.Minimum})
	}
	return result, nil
}

func validate(ctx context.Context, server tfprotov6.ProviderServer, item entry, values map[string]json.RawMessage) error {
	data, err := json.Marshal(values)
	if err != nil {
		return err
	}
	config := &tfprotov6.DynamicValue{JSON: data}
	if item.dataSource {
		response, err := server.ValidateDataResourceConfig(ctx, &tfprotov6.ValidateDataResourceConfigRequest{TypeName: "serval_" + item.name, Config: config})
		if err != nil {
			return err
		}
		return diagnosticsError(response.Diagnostics)
	}
	response, err := server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{TypeName: "serval_" + item.name, Config: config})
	if err != nil {
		return err
	}
	return diagnosticsError(response.Diagnostics)
}

func diagnosticsError(diagnostics []*tfprotov6.Diagnostic) error {
	var errors []string
	for _, diagnostic := range diagnostics {
		if diagnostic.Severity == tfprotov6.DiagnosticSeverityError {
			errors = append(errors, diagnostic.Summary+": "+diagnostic.Detail)
		}
	}
	if len(errors) > 0 {
		return fmt.Errorf("%s", strings.Join(errors, "; "))
	}
	return nil
}

func keys[T any](values map[string]T) []string {
	result := make([]string, 0, len(values))
	for name := range values {
		result = append(result, name)
	}
	slices.Sort(result)
	return result
}
