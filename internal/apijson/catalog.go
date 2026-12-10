package apijson

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

type Presence struct {
	Omitted    string
	Null       string
	Empty      string
	ClearValue json.RawMessage
}

type Projection struct {
	Fields               map[string]ProjectionField
	Element              *Projection
	AdditionalProperties *Projection
	Nullable             bool
}

// Optional nested nulls are omitted; nested clearing needs an explicit contract.
type ProjectionField struct {
	Name       string
	Required   bool
	Nullable   bool
	Projection *Projection
}

// present is supplied by the caller: a Terraform null alone cannot distinguish
// omitted configuration from an explicit request to clear a remote field.
func EncodeInput(ctx context.Context, value attr.Value, present bool, policy Presence, projection *Projection) (json.RawMessage, bool, error) {
	if policy.Omitted != "omit" && policy.Omitted != "error" && policy.Omitted != "clear" ||
		policy.Null != "reject" && policy.Null != "send" && policy.Null != "clear" ||
		policy.Empty != "send" && policy.Empty != "reject" {
		return nil, false, fmt.Errorf("apijson: invalid presence policy")
	}
	if !present {
		if policy.Omitted == "error" {
			return nil, false, fmt.Errorf("apijson: required input is missing")
		}
		if policy.Omitted == "clear" {
			if !json.Valid(policy.ClearValue) {
				return nil, false, fmt.Errorf("apijson: clear value is not valid JSON")
			}
			return bytes.Clone(policy.ClearValue), true, nil
		}
		return nil, false, nil
	}
	if value == nil {
		return nil, false, fmt.Errorf("apijson: present input has no Terraform value")
	}
	if value.IsUnknown() {
		return nil, false, fmt.Errorf("apijson: input is unknown")
	}
	if value.IsNull() {
		switch policy.Null {
		case "reject":
			return nil, false, fmt.Errorf("apijson: input cannot be null")
		case "send":
			return json.RawMessage("null"), true, nil
		case "clear":
			if !json.Valid(policy.ClearValue) {
				return nil, false, fmt.Errorf("apijson: clear value is not valid JSON")
			}
			return bytes.Clone(policy.ClearValue), true, nil
		}
	}
	raw, err := encodeProjection(ctx, value, projection)
	if err != nil {
		return nil, false, err
	}
	if !json.Valid(raw) {
		return nil, false, fmt.Errorf("apijson: input cannot be represented as JSON")
	}
	if policy.Empty == "reject" && emptyJSON(raw) {
		return nil, false, fmt.Errorf("apijson: input cannot be empty")
	}
	return raw, true, nil
}

func encodeProjection(ctx context.Context, value attr.Value, projection *Projection) (json.RawMessage, error) {
	if value == nil || value.IsNull() {
		if projection != nil && !projection.Nullable {
			return nil, fmt.Errorf("apijson: nested value cannot be null")
		}
		return json.RawMessage("null"), nil
	}
	if value.IsUnknown() {
		return nil, fmt.Errorf("apijson: nested input is unknown")
	}
	if projection != nil && projection.Fields == nil && projection.Element == nil && projection.AdditionalProperties == nil {
		typeOfValue := value.Type(ctx).TerraformType(ctx)
		if typeOfValue.Is(tftypes.String) || typeOfValue.Is(tftypes.Number) || typeOfValue.Is(tftypes.Bool) {
			projection = nil
		}
	}
	if projection == nil {
		tfValue, err := value.ToTerraformValue(ctx)
		if err != nil {
			return nil, fmt.Errorf("apijson: invalid Terraform input")
		}
		if !tfValue.IsFullyKnown() {
			return nil, fmt.Errorf("apijson: nested input is unknown")
		}
		encoder := &encoder{dateFormat: time.RFC3339, exactNumbers: true}
		return encoder.marshal(value, value)
	}
	unwrapped, diagnostics := UnwrapTerraformAttrValue(ctx, value)
	if diagnostics.HasError() {
		return nil, fmt.Errorf("apijson: input cannot be unwrapped")
	}
	switch values := unwrapped.(type) {
	case map[string]attr.Value:
		result := map[string]json.RawMessage{}
		if projection.Fields != nil {
			keys := make([]string, 0, len(projection.Fields))
			for key := range projection.Fields {
				keys = append(keys, key)
			}
			slices.Sort(keys)
			for _, key := range keys {
				field := projection.Fields[key]
				child := values[key]
				if child == nil || child.IsNull() {
					if !field.Required {
						continue
					}
					if child == nil || !field.Nullable {
						return nil, fmt.Errorf("apijson: field %s is required", key)
					}
				}
				var raw json.RawMessage
				var err error
				if child.IsNull() {
					raw = json.RawMessage("null")
				} else {
					raw, err = encodeProjection(ctx, child, field.Projection)
				}
				if err != nil {
					return nil, fmt.Errorf("field %s: %w", key, err)
				}
				name := field.Name
				if name == "" {
					name = key
				}
				if _, exists := result[name]; exists {
					return nil, fmt.Errorf("apijson: duplicate projected field %s", name)
				}
				result[name] = raw
			}
		}
		if projection.AdditionalProperties != nil {
			for key, child := range values {
				if _, declared := projection.Fields[key]; declared {
					continue
				}
				raw, err := encodeProjection(ctx, child, projection.AdditionalProperties)
				if err != nil {
					return nil, fmt.Errorf("apijson: map element could not be encoded: %w", err)
				}
				if _, exists := result[key]; exists {
					return nil, fmt.Errorf("apijson: duplicate projected field")
				}
				result[key] = raw
			}
		}
		if projection.Fields == nil && projection.AdditionalProperties == nil {
			return nil, fmt.Errorf("apijson: object input requires a field projection")
		}
		return json.Marshal(result)
	case []attr.Value:
		if projection.Element == nil {
			return nil, fmt.Errorf("apijson: collection input requires an element projection")
		}
		result := make([]json.RawMessage, len(values))
		for i, child := range values {
			raw, err := encodeProjection(ctx, child, projection.Element)
			if err != nil {
				return nil, fmt.Errorf("element %d: %w", i, err)
			}
			result[i] = raw
		}
		return json.Marshal(result)
	default:
		if projection.Fields != nil || projection.Element != nil || projection.AdditionalProperties != nil {
			return nil, fmt.Errorf("apijson: input does not match its projection")
		}
		return encodeProjection(ctx, value, nil)
	}
}

func emptyJSON(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return bytes.Equal(trimmed, []byte(`""`)) || bytes.Equal(trimmed, []byte("[]")) || bytes.Equal(trimmed, []byte("{}"))
}

func SetPath(document json.RawMessage, path []string, value json.RawMessage) (json.RawMessage, error) {
	if !json.Valid(value) {
		return nil, fmt.Errorf("apijson: input is not valid JSON")
	}
	if len(path) == 0 {
		if len(document) != 0 && string(bytes.TrimSpace(document)) != "{}" {
			return nil, fmt.Errorf("apijson: input path overlaps an existing value")
		}
		return bytes.Clone(value), nil
	}
	if len(document) == 0 {
		document = json.RawMessage("{}")
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(document, &object); err != nil || object == nil {
		return nil, fmt.Errorf("apijson: input path requires an object")
	}
	key := path[0]
	previous, exists := object[key]
	if len(path) == 1 && exists {
		return nil, fmt.Errorf("apijson: input path overlaps an existing value")
	}
	child, err := SetPath(previous, path[1:], value)
	if err != nil {
		return nil, err
	}
	object[key] = child
	return json.Marshal(object)
}

func GetPath(document json.RawMessage, path []string) (json.RawMessage, bool, error) {
	if !json.Valid(document) {
		return nil, false, fmt.Errorf("apijson: response is not valid JSON")
	}
	current := document
	for _, key := range path {
		if bytes.Equal(bytes.TrimSpace(current), []byte("null")) {
			return nil, false, nil
		}
		var object map[string]json.RawMessage
		if err := json.Unmarshal(current, &object); err != nil || object == nil {
			return nil, false, fmt.Errorf("apijson: response path requires an object")
		}
		var present bool
		current, present = object[key]
		if !present {
			return nil, false, nil
		}
	}
	return bytes.Clone(current), true, nil
}

var errCatalogCollection = errors.New("apijson: use typed customfield collections in generated response models")

// Typed customfield models retain API property names and collection element types.
func DecodeValue(raw json.RawMessage, to any) error {
	if !json.Valid(raw) {
		return fmt.Errorf("apijson: response value is not valid JSON")
	}
	value := reflect.ValueOf(to)
	if !value.IsValid() || value.Kind() != reflect.Pointer || value.IsNil() {
		return fmt.Errorf("apijson: decode target must be a nonnil pointer")
	}
	decoder := &decoderBuilder{root: true, dateFormat: time.RFC3339, strictValues: true}
	temporary := reflect.New(value.Elem().Type())
	temporary.Elem().Set(value.Elem())
	if err := decoder.unmarshal(raw, temporary.Interface()); err != nil {
		if errors.Is(err, errCatalogCollection) {
			return errCatalogCollection
		}
		return fmt.Errorf("apijson: response value does not match its Terraform type")
	}
	value.Elem().Set(temporary.Elem())
	return nil
}

func catalogCollectionType(t reflect.Type) bool {
	return t == reflect.TypeOf(basetypes.ListValue{}) || t == reflect.TypeOf(basetypes.SetValue{}) ||
		t == reflect.TypeOf(basetypes.MapValue{}) || t == reflect.TypeOf(basetypes.ObjectValue{})
}

func MatchesInputCondition(ctx context.Context, value attr.Value, state string) (bool, error) {
	if value == nil || value.IsUnknown() {
		return false, fmt.Errorf("apijson: condition input is unknown")
	}
	switch state {
	case "null":
		return value.IsNull(), nil
	case "empty":
		if value.IsNull() {
			return false, nil
		}
		raw, err := encodeProjection(ctx, value, nil)
		if err != nil {
			return false, err
		}
		return emptyJSON(raw), nil
	default:
		return false, fmt.Errorf("apijson: invalid input condition")
	}
}
