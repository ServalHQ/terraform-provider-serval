package apijson

import (
	"bytes"
	"encoding/json"
	"fmt"
)

type ResponseProjection struct {
	IntegerString        bool
	Fields               map[string]*ResponseProjection
	Element              *ResponseProjection
	AdditionalProperties *ResponseProjection
}

// Quoted integers are accepted only where the public schema declares that wire form.
func DecodeResponseValue(raw json.RawMessage, to any, projection *ResponseProjection) error {
	normalized, err := normalizeResponse(raw, projection)
	if err != nil {
		return fmt.Errorf("apijson: response does not match its declared numeric representation")
	}
	return DecodeValue(normalized, to)
}

func normalizeResponse(raw json.RawMessage, projection *ResponseProjection) (json.RawMessage, error) {
	if projection == nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return raw, nil
	}
	if projection.IntegerString {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || trimmed[0] != '"' {
			return raw, nil
		}
		var lexical string
		if err := json.Unmarshal(raw, &lexical); err != nil {
			return nil, err
		}
		decoder := json.NewDecoder(bytes.NewBufferString(lexical))
		decoder.UseNumber()
		var value any
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		if _, ok := value.(json.Number); !ok || !json.Valid([]byte(lexical)) {
			return nil, fmt.Errorf("invalid number")
		}
		return json.RawMessage(lexical), nil
	}
	if projection.Element != nil {
		var elements []json.RawMessage
		if err := json.Unmarshal(raw, &elements); err != nil {
			return nil, err
		}
		for index, element := range elements {
			value, err := normalizeResponse(element, projection.Element)
			if err != nil {
				return nil, err
			}
			elements[index] = value
		}
		return json.Marshal(elements)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	for name, field := range fields {
		child, exists := projection.Fields[name]
		if !exists {
			child = projection.AdditionalProperties
		}
		value, err := normalizeResponse(field, child)
		if err != nil {
			return nil, err
		}
		fields[name] = value
	}
	return json.Marshal(fields)
}
