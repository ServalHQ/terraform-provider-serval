package apijson

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timetypes/timetypes"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/ServalHQ/terraform-provider-serval/internal/customfield"
	typehelpers "github.com/ServalHQ/terraform-provider-serval/internal/types"
)

var catalogPresence = Presence{Omitted: "omit", Null: "reject", Empty: "send"}

func TestCatalogInputPresence(t *testing.T) {
	ctx := context.Background()
	for _, test := range []struct {
		name     string
		value    attr.Value
		present  bool
		policy   Presence
		want     string
		included bool
		wantErr  string
	}{
		{name: "omitted", value: types.StringNull(), policy: catalogPresence},
		{name: "required_missing", policy: Presence{Omitted: "error", Null: "reject", Empty: "send"}, wantErr: "missing"},
		{name: "null_rejected", value: types.StringNull(), present: true, policy: catalogPresence, wantErr: "null"},
		{name: "null_sent", value: types.StringNull(), present: true, policy: Presence{Omitted: "omit", Null: "send", Empty: "send"}, want: "null", included: true},
		{name: "null_clears", value: types.StringNull(), present: true, policy: Presence{Omitted: "omit", Null: "clear", Empty: "send", ClearValue: json.RawMessage(`{"values":[]}`)}, want: `{"values":[]}`, included: true},
		{name: "invalid_clear", value: types.StringNull(), present: true, policy: Presence{Omitted: "omit", Null: "clear", Empty: "send"}, wantErr: "clear"},
		{name: "omitted_clears", value: types.StringNull(), present: false, policy: Presence{Omitted: "clear", Null: "reject", Empty: "reject", ClearValue: json.RawMessage(`""`)}, want: `""`, included: true},
		{name: "omitted_invalid_clear", value: types.StringNull(), present: false, policy: Presence{Omitted: "clear", Null: "reject", Empty: "reject"}, wantErr: "clear"},
		{name: "unknown", value: types.StringUnknown(), present: true, policy: catalogPresence, wantErr: "unknown"},
		{name: "false", value: types.BoolValue(false), present: true, policy: catalogPresence, want: "false", included: true},
		{name: "zero", value: types.Int64Value(0), present: true, policy: catalogPresence, want: "0", included: true},
		{name: "empty_string", value: types.StringValue(""), present: true, policy: catalogPresence, want: `""`, included: true},
		{name: "reject_empty_string", value: types.StringValue(""), present: true, policy: Presence{Omitted: "omit", Null: "reject", Empty: "reject"}, wantErr: "empty"},
		{name: "empty_list", value: types.ListValueMust(types.StringType, nil), present: true, policy: catalogPresence, want: "[]", included: true},
		{name: "reject_empty_list", value: types.ListValueMust(types.StringType, nil), present: true, policy: Presence{Omitted: "omit", Null: "reject", Empty: "reject"}, wantErr: "empty"},
		{name: "invalid_policy", value: types.StringValue("valid"), present: true, wantErr: "policy"},
		{name: "nil_present", present: true, policy: catalogPresence, wantErr: "no Terraform value"},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw, included, err := EncodeInput(ctx, test.value, test.present, test.policy, nil)
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) || included || raw != nil {
					t.Fatalf("EncodeInput = %q, %v, %v; want %q", raw, included, err, test.wantErr)
				}
				return
			}
			if err != nil || included != test.included || string(raw) != test.want {
				t.Fatalf("EncodeInput = %q, %v, %v; want %q, %v", raw, included, err, test.want, test.included)
			}
		})
	}
}

type catalogNestedModel struct {
	DisplayName types.String `tfsdk:"display_name" json:"displayName"`
	Count       types.Int64  `tfsdk:"count" json:"count"`
	ReadOnly    types.String `tfsdk:"read_only" json:"readOnly"`
	Nullable    types.String `tfsdk:"nullable" json:"nullable"`
}

func TestCatalogProjectionUsesWritableChildren(t *testing.T) {
	ctx := context.Background()
	model := catalogNestedModel{DisplayName: types.StringValue("name"), Count: types.Int64Value(9007199254740993), ReadOnly: types.StringUnknown()}
	value := customfield.NewObjectMust(ctx, &model)
	projection := &Projection{Fields: map[string]ProjectionField{
		"display_name": {Name: "displayName", Required: true},
		"count":        {Required: true},
		"nullable":     {},
	}}
	raw, included, err := EncodeInput(ctx, value, true, catalogPresence, projection)
	if err != nil || !included || string(raw) != `{"count":9007199254740993,"displayName":"name"}` {
		t.Fatalf("projection = %s, %v, %v", raw, included, err)
	}
	if _, _, err := EncodeInput(ctx, value, true, catalogPresence, nil); err == nil {
		t.Fatal("unprojected unknown field was silently omitted")
	}
	model.DisplayName = types.StringUnknown()
	value = customfield.NewObjectMust(ctx, &model)
	if _, _, err := EncodeInput(ctx, value, true, catalogPresence, projection); err == nil || !strings.Contains(err.Error(), "display_name") {
		t.Fatalf("writable unknown should identify its field: %v", err)
	}
	model.DisplayName = types.StringNull()
	value = customfield.NewObjectMust(ctx, &model)
	if _, _, err := EncodeInput(ctx, value, true, catalogPresence, projection); err == nil {
		t.Fatal("required nested null was accepted")
	}
	projection.Fields["display_name"] = ProjectionField{Name: "displayName", Required: true, Nullable: true}
	raw, _, err = EncodeInput(ctx, value, true, catalogPresence, projection)
	if err != nil || string(raw) != `{"count":9007199254740993,"displayName":null}` {
		t.Fatalf("required nullable field = %s, %v", raw, err)
	}
}

func TestCatalogProjectionCollectionsAndShapes(t *testing.T) {
	ctx := context.Background()
	model := catalogNestedModel{DisplayName: types.StringValue("name"), ReadOnly: types.StringUnknown()}
	projection := &Projection{Element: &Projection{Fields: map[string]ProjectionField{"display_name": {Name: "displayName", Required: true}}}}
	for _, value := range []attr.Value{
		customfield.NewObjectListMust(ctx, []catalogNestedModel{model}),
		customfield.NewObjectSetMust(ctx, []catalogNestedModel{model}),
	} {
		raw, _, err := EncodeInput(ctx, value, true, catalogPresence, projection)
		if err != nil || string(raw) != `[{"displayName":"name"}]` {
			t.Fatalf("nested collection = %s, %v", raw, err)
		}
	}
	mapValue := types.MapValueMust(types.Int64Type, map[string]attr.Value{"literal.key": types.Int64Value(9007199254740993)})
	raw, _, err := EncodeInput(ctx, mapValue, true, catalogPresence, &Projection{AdditionalProperties: &Projection{}})
	if err != nil || string(raw) != `{"literal.key":9007199254740993}` {
		t.Fatalf("map = %s, %v", raw, err)
	}
	timestamp, diags := timetypes.NewRFC3339Value("2026-12-03T01:02:03Z")
	if diags.HasError() {
		t.Fatal(diags)
	}
	raw, _, err = EncodeInput(ctx, timestamp, true, catalogPresence, &Projection{})
	if err != nil || string(raw) != `"2026-12-03T01:02:03Z"` {
		t.Fatalf("timestamp = %s, %v", raw, err)
	}
	for _, value := range []attr.Value{
		types.ListValueMust(types.StringType, []attr.Value{types.StringUnknown()}),
		types.SetValueMust(types.StringType, []attr.Value{types.StringUnknown()}),
		types.MapValueMust(types.StringType, map[string]attr.Value{"key": types.StringUnknown()}),
	} {
		if _, _, err := EncodeInput(ctx, value, true, catalogPresence, nil); err == nil {
			t.Fatalf("nested unknown accepted for %T", value)
		}
	}
	for _, test := range []struct {
		value      attr.Value
		projection *Projection
	}{
		{types.StringValue("secret"), &Projection{Fields: map[string]ProjectionField{}}},
		{types.ListValueMust(types.StringType, nil), &Projection{}},
		{mapValue, &Projection{}},
		{types.ListValueMust(types.StringType, []attr.Value{types.StringNull()}), &Projection{Element: &Projection{}}},
	} {
		if _, _, err := EncodeInput(ctx, test.value, true, catalogPresence, test.projection); err == nil {
			t.Fatalf("invalid projection accepted for %T", test.value)
		}
	}
}

func TestCatalogPathsPreservePresenceAndLiteralKeys(t *testing.T) {
	original := json.RawMessage(`{"existing":1}`)
	document, err := SetPath(original, []string{"wrapper", "literal.key"}, json.RawMessage(`[]`))
	if err != nil || string(original) != `{"existing":1}` || string(document) != `{"existing":1,"wrapper":{"literal.key":[]}}` {
		t.Fatalf("SetPath = %s, %v; original = %s", document, err, original)
	}
	document, err = SetPath(document, []string{"wrapper", "null"}, json.RawMessage(`null`))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		path    []string
		want    string
		present bool
	}{
		{[]string{"wrapper", "literal.key"}, `[]`, true},
		{[]string{"wrapper", "null"}, `null`, true},
		{[]string{"wrapper", "missing"}, ``, false},
		{[]string{"wrapper", "null", "descendant"}, ``, false},
	} {
		raw, present, err := GetPath(document, test.path)
		if err != nil || present != test.present || string(raw) != test.want {
			t.Fatalf("GetPath(%v) = %s, %v, %v", test.path, raw, present, err)
		}
	}
	for _, path := range [][]string{{"existing"}, {"existing", "child"}, {"wrapper"}, {"wrapper", "null", "child"}} {
		if _, err := SetPath(document, path, json.RawMessage(`"secret"`)); err == nil {
			t.Fatalf("overlapping path accepted: %v", path)
		}
	}
	if _, _, err := GetPath(document, []string{"existing", "child"}); err == nil {
		t.Fatal("scalar ancestor accepted")
	}
	for _, invalid := range []string{"", "{", "{} {}"} {
		if _, _, err := GetPath(json.RawMessage(invalid), nil); err == nil {
			t.Fatalf("invalid response accepted: %q", invalid)
		}
		if _, err := SetPath(nil, []string{"field"}, json.RawMessage(invalid)); err == nil {
			t.Fatalf("invalid input accepted: %q", invalid)
		}
	}
}

func TestCatalogExactNumbersAndLegacyIsolation(t *testing.T) {
	ctx := context.Background()
	for _, lexical := range []string{"9007199254740993", "-9223372036854775808", "9223372036854775807", "1.23456789012345678901234567890123456789", "1e-30"} {
		t.Run(lexical, func(t *testing.T) {
			original := typehelpers.NewNumberValueFromStringUnsafe(lexical)
			legacyBefore, err := Marshal(original)
			if err != nil {
				t.Fatal(err)
			}
			raw, _, err := EncodeInput(ctx, original, true, catalogPresence, nil)
			if err != nil {
				t.Fatal(err)
			}
			var decoded types.Number
			if err := DecodeValue(raw, &decoded); err != nil || !decoded.Equal(original) {
				t.Fatalf("numeric round trip = %s, %s, %v", raw, decoded.String(), err)
			}
			legacyAfter, err := Marshal(original)
			if err != nil || string(legacyBefore) != string(legacyAfter) {
				t.Fatalf("catalog mode affected legacy encoding: %s -> %s", legacyBefore, legacyAfter)
			}
		})
	}
	for _, lexical := range []string{"9007199254740993", "-9223372036854775808", "9223372036854775807", "1e3", "1.0"} {
		var value types.Int64
		if err := DecodeValue(json.RawMessage(lexical), &value); err != nil {
			t.Fatalf("valid integer %s: %v", lexical, err)
		}
		raw, _, err := EncodeInput(ctx, value, true, catalogPresence, nil)
		if err != nil {
			t.Fatal(err)
		}
		var roundTrip types.Int64
		if err := DecodeValue(raw, &roundTrip); err != nil || !roundTrip.Equal(value) {
			t.Fatalf("integer round trip failed: %s, %v", raw, err)
		}
	}
	for _, lexical := range []string{"9223372036854775808", "-9223372036854775809", "1.5", "1e-3", "true", `"9007199254740993"`} {
		value := types.Int64Value(42)
		if err := DecodeValue(json.RawMessage(lexical), &value); err == nil || value.ValueInt64() != 42 {
			t.Fatalf("invalid integer %s modified target: %s, %v", lexical, value.String(), err)
		}
	}
	if _, _, err := EncodeInput(ctx, types.Float64Value(math.Inf(1)), true, catalogPresence, nil); err == nil {
		t.Fatal("non-JSON number accepted")
	}
}

type catalogNumericModel struct {
	Count types.Number `tfsdk:"count" json:"count"`
}

func TestCatalogDecodeTypedCollectionsAndModels(t *testing.T) {
	ctx := context.Background()
	var model struct {
		Object customfield.NestedObject[catalogNestedModel]     `json:"object"`
		List   customfield.NestedObjectList[catalogNestedModel] `json:"list"`
		Set    customfield.NestedObjectSet[catalogNestedModel]  `json:"set"`
		Map    customfield.Map[types.Int64]                     `json:"map"`
	}
	raw := json.RawMessage(`{"object":{"displayName":"object","count":9007199254740993},"list":[{"displayName":"list","count":9223372036854775807}],"set":[{"displayName":"set","count":-9223372036854775808}],"map":{"item":9007199254740993}}`)
	if err := DecodeValue(raw, &model); err != nil {
		t.Fatal(err)
	}
	object, diags := model.Object.ValueAny(ctx)
	if diags.HasError() || object.(*catalogNestedModel).DisplayName.ValueString() != "object" || object.(*catalogNestedModel).Count.ValueInt64() != 9007199254740993 {
		t.Fatalf("nested model = %#v, %v", object, diags)
	}
	for _, value := range []attr.Value{model.Object, model.List, model.Set, model.Map} {
		encoded, _, err := EncodeInput(ctx, value, true, catalogPresence, nil)
		if err != nil || !json.Valid(encoded) {
			t.Fatalf("nested model encoding %T = %s, %v", value, encoded, err)
		}
	}
	if err := DecodeValue(json.RawMessage(`{"displayName":"updated"}`), &model.Object); err != nil {
		t.Fatal(err)
	}
	object, diags = model.Object.ValueAny(ctx)
	if diags.HasError() || !object.(*catalogNestedModel).Count.IsNull() {
		t.Fatalf("missing response child retained prior value: %#v, %v", object, diags)
	}
	if err := DecodeValue(json.RawMessage(`{}`), &model); err != nil {
		t.Fatal(err)
	}
	for _, value := range []attr.Value{model.Object, model.List, model.Set, model.Map} {
		if !value.IsNull() {
			t.Fatalf("missing response field retained prior value: %T", value)
		}
		if _, err := value.ToTerraformValue(ctx); err != nil {
			t.Fatalf("missing response field lost its type: %T, %v", value, err)
		}
	}
	for _, test := range []struct {
		value attr.Value
		raw   string
	}{
		{customfield.NullList[types.Int64](ctx), `[9007199254740993,null]`},
		{customfield.NullSet[types.Number](ctx), `[9007199254740993,1.234567890123456789]`},
		{customfield.NullMap[types.Int64](ctx), `{"item":9007199254740993}`},
		{customfield.NullObject[catalogNumericModel](ctx), `{"count":9007199254740993}`},
		{customfield.NullObjectMap[catalogNumericModel](ctx), `{"literal.key":{"count":9007199254740993}}`},
		{customfield.NullMap[customfield.List[types.Int64]](ctx), `{"literal.key":[9007199254740993,null]}`},
	} {
		t.Run(reflect.TypeOf(test.value).Name(), func(t *testing.T) {
			target := reflect.New(reflect.TypeOf(test.value))
			target.Elem().Set(reflect.ValueOf(test.value))
			if err := DecodeValue(json.RawMessage(test.raw), target.Interface()); err != nil {
				t.Fatal(err)
			}
			value := target.Elem().Interface().(attr.Value)
			encoded, _, err := EncodeInput(ctx, value, true, catalogPresence, nil)
			if err != nil {
				t.Fatal(err)
			}
			roundTrip := reflect.New(reflect.TypeOf(test.value))
			roundTrip.Elem().Set(reflect.ValueOf(test.value))
			if err := DecodeValue(encoded, roundTrip.Interface()); err != nil || !roundTrip.Elem().Interface().(attr.Value).Equal(value) {
				t.Fatalf("typed collection lost precision: %s, %v", encoded, err)
			}
			if err := DecodeValue(json.RawMessage("null"), target.Interface()); err != nil || !target.Elem().Interface().(attr.Value).IsNull() {
				t.Fatalf("typed null = %v, %v", target.Elem(), err)
			}
		})
	}
}

func TestCatalogNestedDecodeErrorsAndEmptyMap(t *testing.T) {
	ctx := context.Background()
	for _, raw := range []string{`{"count":1.5}`, `{"count":9223372036854775808}`, `{"displayName":false}`, `[]`, `"private-response-value"`} {
		value := customfield.NewObjectMust(ctx, &catalogNestedModel{Count: types.Int64Value(42)})
		before := value
		if err := DecodeValue(json.RawMessage(raw), &value); err == nil || !value.Equal(before) || strings.Contains(err.Error(), "private-response-value") {
			t.Fatalf("invalid nested response changed value: %s, %v", value.String(), err)
		}
	}
	value := customfield.NewMapMust(ctx, map[string]types.Int64{"previous": types.Int64Value(42)})
	if err := DecodeValue(json.RawMessage(`{}`), &value); err != nil || len(value.Elements()) != 0 || value.IsNull() {
		t.Fatalf("empty map response retained old entries: %s, %v", value.String(), err)
	}
}

func TestCatalogParallelConversions(t *testing.T) {
	ctx := context.Background()
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			for range 8 {
				var value customfield.NestedObjectList[catalogNestedModel]
				if err := DecodeValue(json.RawMessage(`[{"displayName":"name","count":9007199254740993}]`), &value); err != nil {
					t.Error(err)
					return
				}
				if _, _, err := EncodeInput(ctx, value, true, catalogPresence, nil); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestCatalogDecodeRejectsInvalidInputWithoutExposingValues(t *testing.T) {
	for _, raw := range []string{"", "{", "{} {}", `"private-response-value"`, `true`, `1.5`} {
		value := types.Int64Value(42)
		err := DecodeValue(json.RawMessage(raw), &value)
		if err == nil || strings.Contains(err.Error(), "private-response-value") || value.ValueInt64() != 42 {
			t.Fatalf("decode error or atomicity failed: %s, %v", value.String(), err)
		}
	}
	for _, target := range []any{nil, types.StringValue("value"), (*types.String)(nil)} {
		if err := DecodeValue(json.RawMessage(`"value"`), target); err == nil {
			t.Fatalf("invalid target accepted: %T", target)
		}
	}
	for _, value := range []attr.Value{
		types.ListNull(types.Int64Type), types.SetNull(types.NumberType),
		types.MapNull(types.StringType), types.ObjectNull(map[string]attr.Type{"key": types.StringType}),
	} {
		target := reflect.New(reflect.TypeOf(value))
		target.Elem().Set(reflect.ValueOf(value))
		if err := DecodeValue(json.RawMessage(`null`), target.Interface()); err == nil || !strings.Contains(err.Error(), "typed customfield") {
			t.Fatalf("untyped collection needs an actionable rejection: %T, %v", value, err)
		}
	}
}

func TestInputConditions(t *testing.T) {
	for _, tc := range []struct {
		name, state string
		value       attr.Value
		want        bool
		invalid     bool
	}{
		{"null", "null", types.StringNull(), true, false},
		{"non_null", "null", types.StringValue("id"), false, false},
		{"empty_is_not_null", "null", types.StringValue(""), false, false},
		{"null_is_not_empty", "empty", types.StringNull(), false, false},
		{"empty_string", "empty", types.StringValue(""), true, false},
		{"nonempty_string", "empty", types.StringValue("id"), false, false},
		{"empty_list", "empty", types.ListValueMust(types.StringType, nil), true, false},
		{"nonempty_list", "empty", types.ListValueMust(types.StringType, []attr.Value{types.StringValue("id")}), false, false},
		{"empty_set", "empty", types.SetValueMust(types.StringType, nil), true, false},
		{"empty_map", "empty", types.MapValueMust(types.StringType, nil), true, false},
		{"false", "empty", types.BoolValue(false), false, false},
		{"zero", "empty", types.Int64Value(0), false, false},
		{"unknown", "null", types.StringUnknown(), false, true},
		{"nested_unknown", "empty", types.ListValueMust(types.StringType, []attr.Value{types.StringUnknown()}), false, true},
		{"invalid", "other", types.StringValue(""), false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := MatchesInputCondition(context.Background(), tc.value, tc.state)
			if (err != nil) != tc.invalid || got != tc.want {
				t.Fatalf("got %v, %v; want %v invalid=%v", got, err, tc.want, tc.invalid)
			}
		})
	}
}
