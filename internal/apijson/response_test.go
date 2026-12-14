package apijson

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/customfield"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestResponseDefaultsPreservePresentValuesAndAbsentParents(t *testing.T) {
	projection := &ResponseProjection{Fields: map[string]*ResponseProjection{
		"linked": {Fields: map[string]*ResponseProjection{
			"external": {Default: json.RawMessage(`{"ids":[]}`), Fields: map[string]*ResponseProjection{
				"ids": {Default: json.RawMessage(`[]`)},
			}},
		}},
	}}
	for _, tc := range []struct{ input, expected string }{
		{`{}`, `{}`},
		{`{"manual":{}}`, `{"manual":{}}`},
		{`{"linked":null}`, `{"linked":null}`},
		{`{"linked":{}}`, `{"linked":{"external":{"ids":[]}}}`},
		{`{"linked":{"external":null}}`, `{"linked":{"external":{"ids":[]}}}`},
		{`{"linked":{"external":{}}}`, `{"linked":{"external":{"ids":[]}}}`},
		{`{"linked":{"external":{"ids":null}}}`, `{"linked":{"external":{"ids":[]}}}`},
		{`{"linked":{"external":{"ids":["existing"]},"other":null}}`, `{"linked":{"external":{"ids":["existing"]},"other":null}}`},
	} {
		t.Run(tc.input, func(t *testing.T) {
			raw, err := normalizeResponse(json.RawMessage(tc.input), projection)
			if err != nil {
				t.Fatal(err)
			}
			var got, want any
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(tc.expected), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("response = %s, want %s", raw, tc.expected)
			}
		})
	}
}

func TestResponseDefaultsRejectMalformedValues(t *testing.T) {
	type settings struct {
		IDs customfield.List[types.String] `tfsdk:"ids" json:"ids"`
	}
	projection := &ResponseProjection{Fields: map[string]*ResponseProjection{
		"ids": {Default: json.RawMessage(`[]`)},
	}}
	var value customfield.NestedObject[settings]
	if err := DecodeResponseValue(json.RawMessage(`{}`), &value, projection); err != nil {
		t.Fatal(err)
	}
	before := value
	for _, raw := range []string{`{"ids":"private-invalid-value"}`, `{"ids":false}`, `{"ids":{}}`, `"private-invalid-value"`, `[]`} {
		err := DecodeResponseValue(json.RawMessage(raw), &value, projection)
		if err == nil || strings.Contains(err.Error(), "private-invalid-value") || !value.Equal(before) {
			t.Fatalf("malformed value changed state or leaked data: %v", err)
		}
	}
}

func TestDeclaredIntegerStringResponse(t *testing.T) {
	projection := &ResponseProjection{IntegerString: true}
	for _, lexical := range []string{"9007199254740993", "-9223372036854775808", "9223372036854775807", "1e3", "1.0"} {
		var numeric types.Int64
		if err := DecodeValue(json.RawMessage(lexical), &numeric); err != nil {
			t.Fatal(err)
		}
		quoted, _ := json.Marshal(lexical)
		for _, raw := range []json.RawMessage{quoted, json.RawMessage(lexical)} {
			var actual types.Int64
			if err := DecodeResponseValue(raw, &actual, projection); err != nil || !actual.Equal(numeric) {
				t.Fatalf("%s = %s, %v", raw, actual, err)
			}
		}
	}
	for _, raw := range []string{`"9223372036854775808"`, `"-9223372036854775809"`, `"1.5"`, `"1e-3"`, `"true"`, `"null"`, `"1 2"`, `"[]"`, `"private-value"`, `"\"1\""`, `true`, `{}`} {
		value := types.Int64Value(42)
		err := DecodeResponseValue(json.RawMessage(raw), &value, projection)
		if err == nil || value.ValueInt64() != 42 || strings.Contains(err.Error(), "private-value") {
			t.Fatalf("invalid %s modified value or leaked response: %s, %v", raw, value, err)
		}
	}
	value := types.Int64Value(42)
	if err := DecodeResponseValue(json.RawMessage(`null`), &value, projection); err != nil || !value.IsNull() {
		t.Fatalf("null = %s, %v", value, err)
	}
	if err := DecodeResponseValue(json.RawMessage(`"42"`), &value, nil); err == nil {
		t.Fatal("numeric string accepted without schema projection")
	}
	var text types.String
	if err := DecodeResponseValue(json.RawMessage(`"42"`), &text, nil); err != nil || text.ValueString() != "42" {
		t.Fatalf("ordinary string changed: %s, %v", text, err)
	}
}

func TestDeclaredIntegerStringNestedResponse(t *testing.T) {
	type row struct {
		Count types.Int64  `tfsdk:"count" json:"count"`
		Text  types.String `tfsdk:"text" json:"text"`
	}
	var model struct {
		Rows customfield.NestedObjectList[row] `json:"rows"`
		ByID customfield.Map[types.Int64]      `json:"byId"`
	}
	integer := &ResponseProjection{IntegerString: true}
	projection := &ResponseProjection{Fields: map[string]*ResponseProjection{
		"rows": {Element: &ResponseProjection{Fields: map[string]*ResponseProjection{"count": integer}}},
		"byId": {AdditionalProperties: integer},
	}}
	if err := DecodeResponseValue(json.RawMessage(`{"rows":[{"count":"9007199254740993","text":"123"}],"byId":{"a":"9223372036854775807","b":null}}`), &model, projection); err != nil {
		t.Fatal(err)
	}
	raw, _, err := EncodeInput(context.Background(), model.Rows, true, catalogPresence, nil)
	if err != nil || string(raw) != `[{"count":9007199254740993,"text":"123"}]` {
		t.Fatalf("nested normalization = %s, %v", raw, err)
	}
	if model.ByID.Elements()["a"].(types.Int64).ValueInt64() != 9223372036854775807 || !model.ByID.Elements()["b"].IsNull() {
		t.Fatal("map normalization lost integer precision or null")
	}
	before := model.Rows
	if err := DecodeResponseValue(json.RawMessage(`{"rows":[{"count":"1.5"}],"byId":{}}`), &model, projection); err == nil || !before.Equal(model.Rows) {
		t.Fatal("invalid nested response partially mutated target")
	}
}
