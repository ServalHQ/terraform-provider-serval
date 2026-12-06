package directgen

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/zclconf/go-cty/cty"
	ctyjson "github.com/zclconf/go-cty/cty/json"
	"github.com/zclconf/go-cty/cty/msgpack"
)

type snapshot struct {
	attributes    json.RawMessage
	hcl           string
	schemaVersion uint64
	sensitive     [][]statePathStep
}

func decodeSnapshot(ctx context.Context, resource Resource) (snapshot, error) {
	if !hclsyntax.ValidIdentifier(resource.Name) {
		return snapshot{}, fmt.Errorf("invalid Terraform resource name %q", resource.Name)
	}
	entry, ok := GetRegistryEntry(resource.Type)
	if !ok {
		return snapshot{}, fmt.Errorf("unsupported resource type %q", resource.Type)
	}
	model, err := entry.Decode(resource.RawJSON)
	if err != nil {
		return snapshot{}, fmt.Errorf("decode read: %w", err)
	}
	resourceSchema := entry.Schema(ctx)
	resourceSchema.Version = entry.SchemaVersion
	state := tfsdk.State{Schema: resourceSchema}
	if diagnostics := state.Set(ctx, model); diagnostics.HasError() {
		return snapshot{}, fmt.Errorf("convert provider state: %v", diagnostics)
	}
	typeJSON, err := state.Raw.Type().MarshalJSON()
	if err != nil {
		return snapshot{}, err
	}
	valueType, err := ctyjson.UnmarshalType(typeJSON)
	if err != nil {
		return snapshot{}, err
	}
	packed, err := state.Raw.MarshalMsgPack(state.Raw.Type())
	if err != nil {
		return snapshot{}, err
	}
	value, err := msgpack.Unmarshal(packed, valueType)
	if err != nil {
		return snapshot{}, err
	}
	if !value.IsWhollyKnown() {
		return snapshot{}, fmt.Errorf("read response contains unknown values")
	}
	identity := value.GetAttr(entry.IdentityAttribute)
	if identity.IsNull() || identity.AsString() == "" {
		return snapshot{}, fmt.Errorf("read response is missing identity %q", entry.IdentityAttribute)
	}
	attributes, err := ctyjson.Marshal(value, valueType)
	if err != nil {
		return snapshot{}, err
	}
	config, err := configurableObject(value, resourceSchema.Attributes)
	if err != nil {
		return snapshot{}, err
	}
	file := hclwrite.NewEmptyFile()
	block := file.Body().AppendNewBlock("resource", []string{resource.Type, resource.Name})
	names := make([]string, 0, len(config.AsValueMap()))
	for name := range config.AsValueMap() {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		block.Body().SetAttributeValue(name, config.GetAttr(name))
	}
	sensitive, err := sensitivePaths(value, resourceSchema.Attributes, nil)
	if err != nil {
		return snapshot{}, err
	}
	return snapshot{attributes: attributes, hcl: string(file.Bytes()), schemaVersion: uint64(entry.SchemaVersion), sensitive: sensitive}, nil
}

func configurableObject(value cty.Value, attributes map[string]schema.Attribute) (cty.Value, error) {
	result := map[string]cty.Value{}
	for name, attribute := range attributes {
		if !attribute.IsRequired() && !attribute.IsOptional() {
			continue
		}
		field := value.GetAttr(name)
		if field.IsNull() {
			if attribute.IsRequired() {
				return cty.NilVal, fmt.Errorf("required configuration field %q is absent from read response", name)
			}
			continue
		}
		projected, err := configurableValue(field, attribute)
		if err != nil {
			return cty.NilVal, fmt.Errorf("%s: %w", name, err)
		}
		result[name] = projected
	}
	return cty.ObjectVal(result), nil
}

func nestedAttributes(attribute schema.Attribute) map[string]schema.Attribute {
	switch a := attribute.(type) {
	case schema.SingleNestedAttribute:
		return a.Attributes
	case schema.ListNestedAttribute:
		return a.NestedObject.Attributes
	case schema.SetNestedAttribute:
		return a.NestedObject.Attributes
	case schema.MapNestedAttribute:
		return a.NestedObject.Attributes
	default:
		return nil
	}
}

func configurableValue(value cty.Value, attribute schema.Attribute) (cty.Value, error) {
	attributes := nestedAttributes(attribute)
	if attributes == nil {
		return value, nil
	}
	if _, single := attribute.(schema.SingleNestedAttribute); single {
		return configurableObject(value, attributes)
	}
	var list []cty.Value
	object := map[string]cty.Value{}
	for iterator := value.ElementIterator(); iterator.Next(); {
		key, element := iterator.Element()
		if element.IsNull() {
			return cty.NilVal, fmt.Errorf("read response contains a null nested object")
		}
		projected, err := configurableObject(element, attributes)
		if err != nil {
			return cty.NilVal, err
		}
		if value.Type().IsMapType() {
			object[key.AsString()] = projected
		} else {
			list = append(list, projected)
		}
	}
	if value.Type().IsMapType() {
		return cty.ObjectVal(object), nil
	}
	return cty.TupleVal(list), nil
}

type statePathStep struct {
	Type  string `json:"type"`
	Value any    `json:"value"`
}

func sensitivePaths(value cty.Value, attributes map[string]schema.Attribute, prefix []statePathStep) ([][]statePathStep, error) {
	result := [][]statePathStep{}
	for name, attribute := range attributes {
		path := append(append([]statePathStep{}, prefix...), statePathStep{Type: "get_attr", Value: name})
		if attribute.IsSensitive() {
			result = append(result, path)
			continue
		}
		nested := nestedAttributes(attribute)
		field := value.GetAttr(name)
		if nested == nil || field.IsNull() {
			continue
		}
		if _, single := attribute.(schema.SingleNestedAttribute); single {
			paths, err := sensitivePaths(field, nested, path)
			if err != nil {
				return nil, err
			}
			result = append(result, paths...)
			continue
		}
		for it := field.ElementIterator(); it.Next(); {
			key, element := it.Element()
			if element.IsNull() {
				continue
			}
			encoded, err := ctyjson.Marshal(key, cty.DynamicPseudoType)
			if err != nil {
				return nil, err
			}
			child := append(append([]statePathStep{}, path...), statePathStep{Type: "index", Value: json.RawMessage(encoded)})
			paths, err := sensitivePaths(element, nested, child)
			if err != nil {
				return nil, err
			}
			result = append(result, paths...)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		a, _ := json.Marshal(result[i])
		b, _ := json.Marshal(result[j])
		return string(a) < string(b)
	})
	return result, nil
}
