package apijson

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/ServalHQ/terraform-provider-serval/internal/customfield"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// AlignList presents unordered API rows in the previous list's order. Matching
// consumes one row at a time, so repeated tuples retain their multiplicity.
// New or changed rows remain visible, in response order, after matched rows.
func AlignList[T attr.Value](ctx context.Context, current, previous customfield.List[T], keys []string) (customfield.List[T], error) {
	if len(keys) == 0 {
		return current, fmt.Errorf("apijson: list alignment requires tuple fields")
	}
	if current.IsNull() || current.IsUnknown() {
		return current, nil
	}
	rows := current.Elements()
	available := make(map[string][]int, len(rows))
	for i, row := range rows {
		key, known, err := listAlignmentKey(ctx, row, keys)
		if err != nil || !known {
			return current, fmt.Errorf("apijson: response row %d has an invalid alignment tuple", i)
		}
		available[key] = append(available[key], i)
	}
	if previous.IsNull() || previous.IsUnknown() {
		return current, nil
	}
	used := make([]bool, len(rows))
	ordered := make([]attr.Value, 0, len(rows))
	for _, prior := range previous.Elements() {
		key, known, err := listAlignmentKey(ctx, prior, keys)
		if err != nil {
			return current, err
		}
		if !known || len(available[key]) == 0 {
			continue
		}
		index := available[key][0]
		available[key] = available[key][1:]
		used[index] = true
		ordered = append(ordered, rows[index])
	}
	for i, row := range rows {
		if !used[i] {
			ordered = append(ordered, row)
		}
	}
	result, diagnostics := customfield.NewList[T](ctx, ordered)
	if diagnostics.HasError() {
		return current, fmt.Errorf("apijson: aligned list could not be represented")
	}
	return result, nil
}

func listAlignmentKey(ctx context.Context, value attr.Value, keys []string) (string, bool, error) {
	if value == nil || value.IsNull() || value.IsUnknown() {
		return "", false, nil
	}
	object, ok := value.(basetypes.ObjectValuable)
	if !ok {
		return "", false, fmt.Errorf("apijson: list alignment requires object rows")
	}
	row, diagnostics := object.ToObjectValue(ctx)
	if diagnostics.HasError() {
		return "", false, fmt.Errorf("apijson: alignment row could not be read")
	}
	attributes := row.Attributes()
	tuple := make([]json.RawMessage, len(keys))
	for i, key := range keys {
		field, exists := attributes[key]
		if !exists {
			return "", false, fmt.Errorf("apijson: alignment field %s is missing", key)
		}
		if field.IsNull() || field.IsUnknown() {
			return "", false, nil
		}
		raw, err := encodeProjection(ctx, field, nil)
		if err != nil {
			return "", false, fmt.Errorf("apijson: alignment field %s cannot be encoded", key)
		}
		tuple[i] = raw
	}
	raw, err := json.Marshal(tuple)
	return string(raw), true, err
}
