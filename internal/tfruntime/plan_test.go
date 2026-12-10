package tfruntime

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestPreserveNoopComputedPlan(t *testing.T) {
	rowType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"value": tftypes.String, "server_id": tftypes.String}}
	listType := tftypes.List{ElementType: rowType}
	rootType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"name": tftypes.String, "timestamp": tftypes.String, "rows": listType, "omitted": listType, "optional": tftypes.String}}
	s := schema.Schema{Attributes: map[string]schema.Attribute{
		"name":      schema.StringAttribute{Required: true},
		"timestamp": schema.StringAttribute{Computed: true},
		"optional":  schema.StringAttribute{Optional: true},
		"rows":      schema.ListNestedAttribute{Required: true, NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{"value": schema.StringAttribute{Required: true}, "server_id": schema.StringAttribute{Computed: true}}}},
		"omitted":   schema.ListNestedAttribute{Optional: true, Computed: true, NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{"value": schema.StringAttribute{Required: true}, "server_id": schema.StringAttribute{Computed: true}}}},
	}}
	rows := func(value, id any) tftypes.Value {
		return tftypes.NewValue(listType, []tftypes.Value{tftypes.NewValue(rowType, map[string]tftypes.Value{"value": tftypes.NewValue(tftypes.String, value), "server_id": tftypes.NewValue(tftypes.String, id)})})
	}
	root := func(timestamp any, rowValues, omitted tftypes.Value) map[string]tftypes.Value {
		return map[string]tftypes.Value{"name": tftypes.NewValue(tftypes.String, "unchanged"), "timestamp": tftypes.NewValue(tftypes.String, timestamp), "rows": rowValues, "omitted": omitted, "optional": tftypes.NewValue(tftypes.String, "keep")}
	}
	for _, test := range []struct {
		name     string
		mutate   func(map[string]tftypes.Value, map[string]tftypes.Value)
		preserve bool
		disabled bool
		create   bool
		destroy  bool
		replace  bool
	}{
		{name: "computed-only", preserve: true},
		{name: "disabled", disabled: true},
		{name: "create", create: true},
		{name: "destroy", destroy: true},
		{name: "replacement", replace: true},
		{name: "known scalar update", mutate: func(p, c map[string]tftypes.Value) {
			p["name"] = tftypes.NewValue(tftypes.String, "changed")
			c["name"] = p["name"]
		}},
		{name: "configured unknown", mutate: func(p, c map[string]tftypes.Value) {
			p["rows"] = rows(tftypes.UnknownValue, tftypes.UnknownValue)
			c["rows"] = rows(tftypes.UnknownValue, nil)
		}},
		{name: "known nested update", mutate: func(p, c map[string]tftypes.Value) {
			p["rows"] = rows("changed", tftypes.UnknownValue)
			c["rows"] = rows("changed", nil)
		}},
		{name: "explicit collection clear", mutate: func(p, c map[string]tftypes.Value) {
			p["omitted"] = tftypes.NewValue(listType, []tftypes.Value{})
			c["omitted"] = p["omitted"]
		}},
		{name: "scalar removal", mutate: func(p, c map[string]tftypes.Value) {
			p["optional"] = tftypes.NewValue(tftypes.String, nil)
			c["optional"] = p["optional"]
		}},
		{name: "list element removed", mutate: func(p, c map[string]tftypes.Value) {
			p["rows"] = tftypes.NewValue(listType, []tftypes.Value{})
			c["rows"] = p["rows"]
		}},
		{name: "configured computed unknown", mutate: func(p, c map[string]tftypes.Value) { c["omitted"] = tftypes.NewValue(listType, tftypes.UnknownValue) }},
		{name: "default reset", mutate: func(p, c map[string]tftypes.Value) {
			p["omitted"] = tftypes.NewValue(listType, []tftypes.Value{})
			c["omitted"] = tftypes.NewValue(listType, nil)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			prior := tftypes.NewValue(rootType, root("refreshed timestamp", rows("same", "server"), rows("external current value", "external")))
			planned := root(tftypes.UnknownValue, rows("same", tftypes.UnknownValue), tftypes.NewValue(listType, tftypes.UnknownValue))
			configured := root(nil, rows("same", nil), tftypes.NewValue(listType, nil))
			if test.mutate != nil {
				test.mutate(planned, configured)
			}
			plan := tfsdk.Plan{Schema: s, Raw: tftypes.NewValue(rootType, planned)}
			if test.create {
				prior = tftypes.NewValue(rootType, nil)
			}
			if test.destroy {
				plan.Raw = tftypes.NewValue(rootType, nil)
			}
			r := &managedResource[struct{}]{definition: ResourceDefinition[struct{}]{PreserveNoopComputed: !test.disabled, Schema: func(context.Context) schema.Schema { return s }}}
			response := resource.ModifyPlanResponse{Plan: plan}
			if test.replace {
				response.RequiresReplace = path.Paths{path.Root("name")}
			}
			r.ModifyPlan(context.Background(), resource.ModifyPlanRequest{Plan: plan, State: tfsdk.State{Schema: s, Raw: prior}, Config: tfsdk.Config{Schema: s, Raw: tftypes.NewValue(rootType, configured)}}, &response)
			want := plan.Raw
			if test.preserve {
				want = prior
			}
			if !response.Plan.Raw.Equal(want) {
				t.Fatal("plan preservation changed configured inputs or lost refreshed state")
			}
		})
	}
}

func TestPreserveNoopComputedSetConservative(t *testing.T) {
	ctx := context.Background()
	rowType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"value": tftypes.String, "id": tftypes.String}}
	setType := tftypes.Set{ElementType: rowType}
	rootType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"rows": setType}}
	rows := func(id any) tftypes.Value {
		return tftypes.NewValue(setType, []tftypes.Value{tftypes.NewValue(rowType, map[string]tftypes.Value{"value": tftypes.NewValue(tftypes.String, "unchanged"), "id": tftypes.NewValue(tftypes.String, id)})})
	}
	root := func(value tftypes.Value) tftypes.Value {
		return tftypes.NewValue(rootType, map[string]tftypes.Value{"rows": value})
	}
	for _, omitted := range []bool{false, true} {
		t.Run(map[bool]string{false: "configured_set_keeps_plan", true: "whole_omitted_set_restores_state"}[omitted], func(t *testing.T) {
			s := schema.Schema{Attributes: map[string]schema.Attribute{"rows": schema.SetNestedAttribute{Required: !omitted, Optional: omitted, Computed: omitted, NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{"value": schema.StringAttribute{Required: true}, "id": schema.StringAttribute{Computed: true}}}}}}
			prior := root(rows("id"))
			configured, planned := rows(nil), rows(tftypes.UnknownValue)
			if omitted {
				configured = tftypes.NewValue(setType, nil)
				planned = tftypes.NewValue(setType, tftypes.UnknownValue)
			}
			plan := tfsdk.Plan{Schema: s, Raw: root(planned)}
			r := &managedResource[struct{}]{definition: ResourceDefinition[struct{}]{PreserveNoopComputed: true, Schema: func(context.Context) schema.Schema { return s }}}
			response := resource.ModifyPlanResponse{Plan: plan}
			r.ModifyPlan(ctx, resource.ModifyPlanRequest{Plan: plan, State: tfsdk.State{Schema: s, Raw: prior}, Config: tfsdk.Config{Schema: s, Raw: root(configured)}}, &response)
			want := plan.Raw
			if omitted {
				want = prior
			}
			if !response.Plan.Raw.Equal(want) {
				t.Fatal("set membership or omission handling changed")
			}
		})
	}
}
