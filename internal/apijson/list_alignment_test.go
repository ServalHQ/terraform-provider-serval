package apijson

import (
	"context"
	"reflect"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/customfield"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type alignmentRow struct {
	ID     types.String `tfsdk:"id" json:"id"`
	Name   types.String `tfsdk:"name" json:"name"`
	Offset types.Int64  `tfsdk:"offset" json:"offset"`
}

func TestAlignListPreservesMultiplicityAndDrift(t *testing.T) {
	ctx := context.Background()
	row := func(id, name string, offset int64) attr.Value {
		return customfield.NewObjectMust(ctx, &alignmentRow{ID: types.StringValue(id), Name: types.StringValue(name), Offset: types.Int64Value(offset)})
	}
	list := func(rows ...attr.Value) customfield.List[customfield.NestedObject[alignmentRow]] {
		return customfield.NewListMust[customfield.NestedObject[alignmentRow]](ctx, rows)
	}
	current := list(row("a", "same", -60), row("b", "same", -60), row("c", "same", 60), row("new", "external", 0))
	previous := list(row("c", "same", 60), row("a", "same", -60), row("gone", "deleted", 90), row("b", "same", -60))
	aligned, err := AlignList(ctx, current, previous, []string{"name", "offset"})
	if err != nil {
		t.Fatal(err)
	}
	values, _ := aligned.Value(ctx)
	var ids []string
	for _, value := range values {
		ids = append(ids, value.Attributes()["id"].(types.String).ValueString())
	}
	if !reflect.DeepEqual(ids, []string{"c", "a", "b", "new"}) {
		t.Fatalf("alignment lost duplicates or drift: %v", ids)
	}
	if len(current.Elements()) != 4 {
		t.Fatal("alignment modified the response")
	}
	removed, err := AlignList(ctx, list(row("a", "same", -60)), previous, []string{"name", "offset"})
	if err != nil || len(removed.Elements()) != 1 {
		t.Fatalf("missing remote duplicate was restored: %v", err)
	}
	for name, prior := range map[string]customfield.List[customfield.NestedObject[alignmentRow]]{
		"import":  customfield.NullList[customfield.NestedObject[alignmentRow]](ctx),
		"unknown": customfield.UnknownList[customfield.NestedObject[alignmentRow]](ctx),
		"empty":   list(),
	} {
		t.Run(name, func(t *testing.T) {
			got, err := AlignList(ctx, current, prior, []string{"name", "offset"})
			if err != nil || !got.Equal(current) {
				t.Fatalf("response order changed without prior order: %v", err)
			}
		})
	}
	unknownRow := customfield.NewObjectMust(ctx, &alignmentRow{ID: types.StringUnknown(), Name: types.StringUnknown(), Offset: types.Int64Value(-60)})
	got, err := AlignList(ctx, current, list(unknownRow), []string{"name", "offset"})
	if err != nil || !got.Equal(current) {
		t.Fatalf("unknown prior tuple discarded rows: %v", err)
	}
	if _, err := AlignList(ctx, list(unknownRow), previous, []string{"name", "offset"}); err == nil {
		t.Fatal("unknown response tuple was accepted")
	}
	if _, err := AlignList(ctx, current, previous, []string{"missing"}); err == nil {
		t.Fatal("missing tuple field was accepted")
	}
}

func TestAlignListTupleEncodingAvoidsCollisions(t *testing.T) {
	ctx := context.Background()
	row := func(name string, offset int64) customfield.NestedObject[alignmentRow] {
		return customfield.NewObjectMust(ctx, &alignmentRow{ID: types.StringUnknown(), Name: types.StringValue(name), Offset: types.Int64Value(offset)})
	}
	a, _, err := listAlignmentKey(ctx, row("a,1", 2), []string{"name", "offset"})
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := listAlignmentKey(ctx, row("a", 12), []string{"name", "offset"})
	if err != nil || a == b {
		t.Fatalf("tuple keys collided: %v", err)
	}
}
