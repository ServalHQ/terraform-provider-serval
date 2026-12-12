package tfruntime

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func scopedFixture(t *testing.T) *managedResource[fixtureModel] {
	r := fixtureResource(t)
	r.definition.ImportFields = []ImportField[fixtureModel]{
		{Name: "name", Get: func(m fixtureModel) types.String { return m.Name }, Set: func(m *fixtureModel, v types.String) { m.Name = v }},
		{Name: "id", Get: func(m fixtureModel) types.String { return m.ID }, Set: func(m *fixtureModel, v types.String) { m.ID = v }},
	}
	// Generated decoders retain request-only scope fields from their input model.
	decode := r.definition.Read.Decode
	r.definition.Read.Decode = func(data json.RawMessage, inputs fixtureModel) (fixtureModel, error) {
		result, err := decode(data, inputs)
		result.Name = inputs.Name
		return result, err
	}
	r.definition.Create.Decode = r.definition.Read.Decode
	return r
}

func TestCompoundImportValidatesEverySegmentBeforeRead(t *testing.T) {
	ctx := context.Background()
	for _, id := range []string{"workspace", "workspace/id/extra", "/id", "workspace/", "workspace/%zz", "%zz/id"} {
		t.Run(id, func(t *testing.T) {
			r := scopedFixture(t)
			r.definition.Read.Call = func(context.Context, papi.ClientInterface, fixtureModel, map[string]bool) (*http.Response, error) {
				t.Fatal("invalid import issued a request")
				return nil, nil
			}
			result := resource.ImportStateResponse{State: tfsdk.State{Schema: fixtureSchema(ctx)}}
			r.ImportState(ctx, resource.ImportStateRequest{ID: id}, &result)
			if !result.Diagnostics.HasError() || !result.State.Raw.IsNull() {
				t.Fatalf("invalid import populated state: %s", result.Diagnostics)
			}
		})
	}
	r := scopedFixture(t)
	r.definition.Read.Call = func(_ context.Context, _ papi.ClientInterface, m fixtureModel, _ map[string]bool) (*http.Response, error) {
		if m.Name.ValueString() != "workspace/one" || m.ID.ValueString() != "id/two" {
			t.Fatalf("scope/id lost: %+v", m)
		}
		return response(200, `{"id":"id/two"}`), nil
	}
	result := resource.ImportStateResponse{State: tfsdk.State{Schema: fixtureSchema(ctx)}}
	r.ImportState(ctx, resource.ImportStateRequest{ID: "workspace%2Fone/id%2Ftwo"}, &result)
	if result.Diagnostics.HasError() {
		t.Fatal(result.Diagnostics)
	}
	var model fixtureModel
	if d := result.State.Get(ctx, &model); d.HasError() {
		t.Fatal(d)
	}
	if model.Name.ValueString() != "workspace/one" || model.ID.ValueString() != "id/two" {
		t.Fatalf("import lost compound identity: %+v", model)
	}
}

func TestCompoundCreateFailureRetainsScopeForRefresh(t *testing.T) {
	ctx := context.Background()
	r := scopedFixture(t)
	r.definition.Create.Call = func(context.Context, papi.ClientInterface, fixtureModel, map[string]bool) (*http.Response, error) {
		return response(200, `{"id":"created"}`), nil
	}
	fail := true
	r.definition.Read.Call = func(_ context.Context, _ papi.ClientInterface, m fixtureModel, _ map[string]bool) (*http.Response, error) {
		if m.Name.ValueString() != "workspace" || m.ID.ValueString() != "created" {
			t.Fatalf("readback lost compound identity: %+v", m)
		}
		if fail {
			return response(500, `{}`), nil
		}
		return response(200, `{"id":"created"}`), nil
	}
	config := fixtureModel{Name: types.StringValue("workspace")}
	plan := config
	plan.ID = types.StringUnknown()
	created := resource.CreateResponse{State: tfsdk.State{Schema: fixtureSchema(ctx)}}
	r.Create(ctx, resource.CreateRequest{Config: fixtureConfig(t, config), Plan: fixturePlan(t, plan)}, &created)
	if !created.Diagnostics.HasError() {
		t.Fatal("expected readback failure")
	}
	var retained fixtureModel
	if d := created.State.Get(ctx, &retained); d.HasError() {
		t.Fatal(d)
	}
	if retained.ID.ValueString() != "created" || retained.Name.ValueString() != "workspace" {
		t.Fatalf("scope lost after remote create: %+v", retained)
	}
	fail = false
	refreshed := resource.ReadResponse{State: created.State}
	r.Read(ctx, resource.ReadRequest{State: created.State}, &refreshed)
	if refreshed.Diagnostics.HasError() {
		t.Fatal(refreshed.Diagnostics)
	}
}

func TestCompoundReadRejectsChangedScope(t *testing.T) {
	ctx := context.Background()
	r := scopedFixture(t)
	r.definition.Read.Decode = fixtureResource(t).definition.Read.Decode
	r.definition.Read.Call = func(context.Context, papi.ClientInterface, fixtureModel, map[string]bool) (*http.Response, error) {
		return response(200, `{"id":"expected","name":"different"}`), nil
	}
	prior := fixtureState(t, fixtureModel{ID: types.StringValue("expected"), Name: types.StringValue("workspace")})
	result := resource.ReadResponse{State: prior}
	r.Read(ctx, resource.ReadRequest{State: prior}, &result)
	if !result.Diagnostics.HasError() || !result.State.Raw.Equal(prior.Raw) {
		t.Fatal("mismatched scope accepted or prior state lost")
	}
}
