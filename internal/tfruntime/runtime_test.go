package tfruntime

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
	"github.com/ServalHQ/terraform-provider-serval/internal/apijson"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

type fixtureModel struct {
	ID        types.String `tfsdk:"id" json:"id"`
	Name      types.String `tfsdk:"name" json:"name"`
	Generated types.String `tfsdk:"generated" json:"generated"`
	Optional  types.String `tfsdk:"optional" json:"optional"`
}

func fixtureSchema(context.Context) schema.Schema {
	return schema.Schema{Attributes: map[string]schema.Attribute{
		"id":        schema.StringAttribute{Computed: true},
		"name":      schema.StringAttribute{Required: true},
		"generated": schema.StringAttribute{Optional: true, Computed: true},
		"optional":  schema.StringAttribute{Optional: true},
	}}
}

func fixtureState(t *testing.T, model fixtureModel) tfsdk.State {
	t.Helper()
	state := tfsdk.State{Schema: fixtureSchema(context.Background())}
	if d := state.Set(context.Background(), &model); d.HasError() {
		t.Fatal(d)
	}
	return state
}

func fixturePlan(t *testing.T, model fixtureModel) tfsdk.Plan {
	state := fixtureState(t, model)
	return tfsdk.Plan{Raw: state.Raw, Schema: state.Schema}
}

func fixtureConfig(t *testing.T, model fixtureModel) tfsdk.Config {
	state := fixtureState(t, model)
	return tfsdk.Config{Raw: state.Raw, Schema: state.Schema}
}

func fixtureResource(t *testing.T) *managedResource[fixtureModel] {
	t.Helper()
	client, err := papi.NewClient("https://example.test")
	if err != nil {
		t.Fatal(err)
	}
	holder := &ClientHolder{}
	holder.Set(client)
	decode := func(data json.RawMessage, inputs fixtureModel) (fixtureModel, error) {
		var result fixtureModel
		err := apijson.DecodeValue(data, &result)
		return result, err
	}
	operation := Operation[fixtureModel]{Decode: decode, IdentityPath: []string{"id"}, Fields: []Field{{Name: "name", Mode: "required", Null: "reject"}, {Name: "generated", Mode: "optional_computed", Null: "reject"}, {Name: "optional", Mode: "optional", Null: "clear"}}}
	return &managedResource[fixtureModel]{client: holder, definition: ResourceDefinition[fixtureModel]{Name: "fixture", Schema: fixtureSchema, Validators: func(context.Context) []resource.ConfigValidator { return nil }, Identity: "id", GetIdentity: func(m fixtureModel) types.String { return m.ID }, SetIdentity: func(m *fixtureModel, id types.String) { m.ID = id }, Create: operation, Update: operation, Read: operation, Delete: Operation[fixtureModel]{}}}
}

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

func TestCreateUnknownComputedPresenceAndReadback(t *testing.T) {
	ctx := context.Background()
	r := fixtureResource(t)
	var calls []string
	r.definition.Create.Call = func(_ context.Context, _ papi.ClientInterface, model fixtureModel, presence map[string]bool) (*http.Response, error) {
		calls = append(calls, "create")
		if presence["generated"] || !presence["name"] || !model.Generated.IsUnknown() {
			t.Fatalf("incorrect configured presence: %+v %+v", presence, model)
		}
		return response(200, `{"id":"new-id","name":"configured","generated":"assigned"}`), nil
	}
	r.definition.Read.Call = func(_ context.Context, _ papi.ClientInterface, model fixtureModel, _ map[string]bool) (*http.Response, error) {
		calls = append(calls, "read")
		if model.ID.ValueString() != "new-id" {
			t.Fatal("readback lost created identity")
		}
		return response(200, `{"id":"new-id","name":"configured","generated":"assigned"}`), nil
	}
	config := fixtureModel{Name: types.StringValue("configured")}
	plan := config
	plan.ID = types.StringUnknown()
	plan.Generated = types.StringUnknown()
	result := resource.CreateResponse{State: tfsdk.State{Schema: fixtureSchema(ctx)}}
	r.Create(ctx, resource.CreateRequest{Config: fixtureConfig(t, config), Plan: fixturePlan(t, plan)}, &result)
	if result.Diagnostics.HasError() {
		t.Fatal(result.Diagnostics)
	}
	var actual fixtureModel
	if d := result.State.Get(ctx, &actual); d.HasError() {
		t.Fatal(d)
	}
	if actual.ID.ValueString() != "new-id" || actual.Generated.ValueString() != "assigned" || strings.Join(calls, ",") != "create,read" {
		t.Fatalf("unexpected final state/calls: %+v %v", actual, calls)
	}
}

func TestCreateFailureRetainsOnlyKnownIdentity(t *testing.T) {
	for _, test := range []struct {
		name, body string
		callErr    error
		known      bool
	}{
		{name: "decode", body: `{"id":"created-id","name":15}`, known: true},
		{name: "readback", body: `{"id":"created-id","name":"configured"}`, known: true},
		{name: "missing_identity", body: `{"name":"configured"}`},
		{name: "lost_response", callErr: errors.New("connection lost")},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			r := fixtureResource(t)
			calls := 0
			r.definition.Create.Call = func(context.Context, papi.ClientInterface, fixtureModel, map[string]bool) (*http.Response, error) {
				calls++
				if test.callErr != nil {
					return nil, test.callErr
				}
				return response(200, test.body), nil
			}
			r.definition.Read.Call = func(context.Context, papi.ClientInterface, fixtureModel, map[string]bool) (*http.Response, error) {
				return response(500, `{"error":"private response"}`), nil
			}
			config := fixtureModel{Name: types.StringValue("configured")}
			plan := config
			plan.ID = types.StringUnknown()
			plan.Generated = types.StringUnknown()
			result := resource.CreateResponse{State: tfsdk.State{Schema: fixtureSchema(ctx)}}
			r.Create(ctx, resource.CreateRequest{Config: fixtureConfig(t, config), Plan: fixturePlan(t, plan)}, &result)
			if !result.Diagnostics.HasError() || calls != 1 {
				t.Fatalf("failure/replay: %+v calls=%d", result.Diagnostics, calls)
			}
			if test.known {
				var actual fixtureModel
				if d := result.State.Get(ctx, &actual); d.HasError() {
					t.Fatal(d)
				}
				if actual.ID.ValueString() != "created-id" || !result.State.Raw.IsFullyKnown() {
					t.Fatalf("identity lost or unknown persisted: %+v", actual)
				}
			} else if !result.State.Raw.IsNull() {
				t.Fatal("unknown creation identity must not fabricate tracked state")
			}
		})
	}
}

func TestUpdateUsesPriorIdentityAndDoesNotReplayFailures(t *testing.T) {
	ctx := context.Background()
	r := fixtureResource(t)
	previous := fixtureModel{ID: types.StringValue("existing"), Name: types.StringValue("old"), Generated: types.StringValue("server")}
	config := fixtureModel{Name: types.StringValue("new")}
	plan := config
	plan.ID = types.StringUnknown()
	plan.Generated = types.StringUnknown()
	calls := 0
	r.definition.Update.Call = func(_ context.Context, _ papi.ClientInterface, model fixtureModel, presence map[string]bool) (*http.Response, error) {
		calls++
		if model.ID.ValueString() != "existing" || presence["generated"] {
			t.Fatalf("wrong update inputs: %+v %+v", model, presence)
		}
		return response(409, `{"secret":"do not expose"}`), nil
	}
	result := resource.UpdateResponse{}
	r.Update(ctx, resource.UpdateRequest{Config: fixtureConfig(t, config), Plan: fixturePlan(t, plan), State: fixtureState(t, previous)}, &result)
	if !result.Diagnostics.HasError() || calls != 1 {
		t.Fatal("failed update must not replay")
	}
	if !result.State.Raw.Equal(fixtureState(t, previous).Raw) {
		t.Fatal("failed update lost previous state")
	}
	for _, d := range result.Diagnostics {
		if strings.Contains(d.Detail(), "secret") {
			t.Fatal("API body leaked")
		}
	}
}

func TestReadAndDeleteStatusSemantics(t *testing.T) {
	for _, status := range []int{200, 404, 401, 403, 409, 500} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			ctx := context.Background()
			r := fixtureResource(t)
			call := func(context.Context, papi.ClientInterface, fixtureModel, map[string]bool) (*http.Response, error) {
				return response(status, `{"id":"existing","name":"read"}`), nil
			}
			r.definition.Read.Call = call
			r.definition.Delete.Call = call
			state := fixtureState(t, fixtureModel{ID: types.StringValue("existing"), Name: types.StringValue("old")})
			read := resource.ReadResponse{}
			r.Read(ctx, resource.ReadRequest{State: state}, &read)
			if read.Diagnostics.HasError() != (status != 200 && status != 404) || read.State.Raw.IsNull() != (status == 404) {
				t.Fatalf("read status %d: %+v", status, read)
			}
			if status != 200 && status != 404 && !read.State.Raw.Equal(state.Raw) {
				t.Fatal("failed read changed state")
			}
			deleted := resource.DeleteResponse{}
			r.Delete(ctx, resource.DeleteRequest{State: state}, &deleted)
			if deleted.Diagnostics.HasError() != (status != 200 && status != 404) || deleted.State.Raw.IsNull() != (status == 200 || status == 404) {
				t.Fatalf("delete status %d: %+v", status, deleted)
			}
		})
	}
}

func TestDataSourceNotFoundIsAnError(t *testing.T) {
	ctx := context.Background()
	r := fixtureResource(t)
	d := NewDataSource(r.client, DataSourceDefinition[fixtureModel]{Name: "fixture", Read: Operation[fixtureModel]{Call: func(context.Context, papi.ClientInterface, fixtureModel, map[string]bool) (*http.Response, error) {
		return response(404, ""), nil
	}}})
	s := datasourceschema.Schema{Attributes: map[string]datasourceschema.Attribute{"id": datasourceschema.StringAttribute{Required: true}, "name": datasourceschema.StringAttribute{Computed: true}, "generated": datasourceschema.StringAttribute{Computed: true}, "optional": datasourceschema.StringAttribute{Computed: true}}}
	state := tfsdk.State{Schema: s}
	if diags := state.Set(ctx, fixtureModel{ID: types.StringValue("missing")}); diags.HasError() {
		t.Fatal(diags)
	}
	result := datasource.ReadResponse{State: tfsdk.State{Schema: s}}
	d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: state.Raw}}, &result)
	if !result.Diagnostics.HasError() {
		t.Fatal("missing data source cannot silently disappear")
	}
}

func TestDataSourcePreservesConfiguredLookupInputs(t *testing.T) {
	for _, test := range []struct {
		name, body string
		valid      bool
	}{
		{name: "matching", body: `{"id":"expected","name":"read"}`, valid: true},
		{name: "missing", body: `{"name":"read"}`},
		{name: "different", body: `{"id":"another","name":"read"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			r := fixtureResource(t)
			d := NewDataSource(r.client, DataSourceDefinition[fixtureModel]{Name: "fixture", Read: Operation[fixtureModel]{
				Fields: []Field{{Name: "id", Mode: "required"}, {Name: "optional", Mode: "optional"}},
				Call: func(context.Context, papi.ClientInterface, fixtureModel, map[string]bool) (*http.Response, error) {
					return response(200, test.body), nil
				},
				Decode: func(data json.RawMessage, inputs fixtureModel) (fixtureModel, error) {
					var returned fixtureModel
					if err := apijson.DecodeValue(data, &returned); err != nil {
						return fixtureModel{}, err
					}
					inputs.ID, inputs.Name = returned.ID, returned.Name
					return inputs, nil
				},
			}})
			s := datasourceschema.Schema{Attributes: map[string]datasourceschema.Attribute{
				"id": datasourceschema.StringAttribute{Required: true}, "name": datasourceschema.StringAttribute{Computed: true},
				"generated": datasourceschema.StringAttribute{Computed: true}, "optional": datasourceschema.StringAttribute{Optional: true},
			}}
			config := tfsdk.State{Schema: s}
			if diagnostics := config.Set(ctx, fixtureModel{ID: types.StringValue("expected"), Optional: types.StringValue("input-only")}); diagnostics.HasError() {
				t.Fatal(diagnostics)
			}
			result := datasource.ReadResponse{State: tfsdk.State{Schema: s}}
			d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: config.Raw}}, &result)
			if result.Diagnostics.HasError() == test.valid {
				t.Fatalf("unexpected lookup validation: %s", result.Diagnostics)
			}
			if test.valid {
				var actual fixtureModel
				if diagnostics := result.State.Get(ctx, &actual); diagnostics.HasError() {
					t.Fatal(diagnostics)
				}
				if actual.ID.ValueString() != "expected" || actual.Optional.ValueString() != "input-only" {
					t.Fatalf("configured input was lost: %+v", actual)
				}
			} else if !result.State.Raw.IsNull() {
				t.Fatal("invalid lookup response must not populate state")
			}
		})
	}
}

func TestImportPreservesEncodedSingleIdentity(t *testing.T) {
	ctx := context.Background()
	r := fixtureResource(t)
	r.definition.Read.Call = func(_ context.Context, _ papi.ClientInterface, model fixtureModel, _ map[string]bool) (*http.Response, error) {
		if model.ID.ValueString() != "a/b" {
			t.Fatal("existing URL-encoded import format changed")
		}
		return response(200, `{"id":"a/b","name":"read"}`), nil
	}
	result := resource.ImportStateResponse{State: tfsdk.State{Schema: fixtureSchema(ctx)}}
	r.ImportState(ctx, resource.ImportStateRequest{ID: "a%2Fb"}, &result)
	if result.Diagnostics.HasError() {
		t.Fatal(result.Diagnostics)
	}
	invalid := resource.ImportStateResponse{State: tfsdk.State{Schema: fixtureSchema(ctx)}}
	r.ImportState(ctx, resource.ImportStateRequest{ID: "a/b"}, &invalid)
	if !invalid.Diagnostics.HasError() {
		t.Fatal("unexpected import segment count accepted")
	}
}

func TestPresenceDistinguishesRemovalFromServerComputed(t *testing.T) {
	previous := fixtureState(t, fixtureModel{Name: types.StringValue("old"), Optional: types.StringValue("owned"), Generated: types.StringValue("assigned")})
	config := fixtureConfig(t, fixtureModel{Name: types.StringValue("new")})
	fields := []Field{{Name: "optional", Mode: "optional", Null: "clear"}, {Name: "generated", Mode: "optional_computed", Null: "reject"}}
	presence, d := inputPresence(context.Background(), config, fixturePlan(t, fixtureModel{Name: types.StringValue("new")}), &previous, fields)
	if d.HasError() || !presence["optional"] || presence["generated"] {
		t.Fatalf("incorrect removal ownership: %+v %+v", presence, d)
	}
	fields[0].Null = "reject"
	if _, d := inputPresence(context.Background(), config, fixturePlan(t, fixtureModel{Name: types.StringValue("new")}), &previous, fields); !d.HasError() {
		t.Fatal("unrepresentable removal silently omitted")
	}
}

func TestPresenceAppliesOmittedClearOnUpdate(t *testing.T) {
	ctx := context.Background()
	for _, previousValue := range []types.String{types.StringValue("owned"), types.StringNull()} {
		previous := fixtureState(t, fixtureModel{Optional: previousValue})
		for _, configured := range []types.String{types.StringNull(), types.StringValue("configured")} {
			model := fixtureModel{Optional: configured}
			presence, d := inputPresence(ctx, fixtureConfig(t, model), fixturePlan(t, model), &previous, []Field{{Name: "optional", Mode: "optional", Omitted: "clear", Null: "reject"}})
			if d.HasError() {
				t.Fatal(d)
			}
			raw, included, err := apijson.EncodeInput(ctx, model.Optional, presence["optional"], apijson.Presence{Omitted: "clear", Null: "reject", Empty: "reject", ClearValue: json.RawMessage(`""`)}, nil)
			want := `""`
			if !configured.IsNull() {
				want = `"configured"`
			}
			if err != nil || !included || string(raw) != want {
				t.Fatalf("previous=%v configured=%v: %s included=%v err=%v", previousValue, configured, raw, included, err)
			}
		}
	}
}

func TestDeclaredMigrationPreservesValuesAndRejectsDataLoss(t *testing.T) {
	ctx := context.Background()
	r := fixtureResource(t)
	r.definition.Version = 1
	r.definition.Upgrades = map[int64]StateUpgrade{0: {Renames: map[string]string{"old_name": "name"}}}
	for _, test := range []struct {
		raw     string
		wantErr bool
	}{
		{raw: `{"id":"existing","old_name":"value","optional":null}`},
		{raw: `{"id":"existing","old_name":"value","name":"collision"}`, wantErr: true},
		{raw: `{"id":"existing","old_name":"value","orphan":"lost"}`, wantErr: true},
		{raw: `{"id":"existing"}`, wantErr: true},
	} {
		out := resource.UpgradeStateResponse{State: tfsdk.State{Schema: r.currentSchema(ctx)}}
		r.UpgradeState(ctx)[0].StateUpgrader(ctx, resource.UpgradeStateRequest{RawState: &tfprotov6.RawState{JSON: []byte(test.raw)}}, &out)
		if out.Diagnostics.HasError() != test.wantErr {
			t.Fatalf("migration %s: %+v", test.raw, out.Diagnostics)
		}
		if !test.wantErr {
			var model fixtureModel
			if d := out.State.Get(ctx, &model); d.HasError() {
				t.Fatal(d)
			}
			if model.ID.ValueString() != "existing" || model.Name.ValueString() != "value" || !model.Generated.IsNull() {
				t.Fatalf("migration lost values: %+v", model)
			}
		}
	}
}

func TestClientHolderIsolationAndConcurrency(t *testing.T) {
	first, _ := papi.NewClient("https://first.example")
	second, _ := papi.NewClient("https://second.example")
	a, b := &ClientHolder{}, &ClientHolder{}
	a.Set(first)
	b.Set(second)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				a.Set(first)
				if value, err := b.Get(); err != nil || value != second {
					t.Error("provider alias lost its client")
				}
				a.Get()
			}
		}()
	}
	wg.Wait()
	a.Set(nil)
	if _, err := a.Get(); err == nil {
		t.Fatal("failed/repeated configuration retained old client")
	}
	var nilHolder *ClientHolder
	if _, err := nilHolder.Get(); err == nil {
		t.Fatal("unconfigured holder accepted")
	}
}

func TestPresenceSendsPlannedDefaults(t *testing.T) {
	ctx := context.Background()
	config := fixtureConfig(t, fixtureModel{Name: types.StringValue("configured")})
	for _, value := range []types.String{types.StringValue("default"), types.StringNull(), types.StringUnknown()} {
		plan := fixturePlan(t, fixtureModel{Name: types.StringValue("configured"), Generated: value})
		presence, d := inputPresence(ctx, config, plan, nil, []Field{{Name: "generated", Mode: "optional_computed", Null: "reject", HasDefault: true}})
		if d.HasError() || presence["generated"] == value.IsNull() {
			t.Fatalf("planned default presence lost: %+v %+v", presence, d)
		}
	}
}

type failedBody struct{ text string }

func (r *failedBody) Read(data []byte) (int, error) {
	n := copy(data, r.text)
	r.text = r.text[n:]
	return n, errors.New("response connection failed")
}
func (*failedBody) Close() error { return nil }

func TestCreateRetainsIdentityReceivedBeforeBodyFailure(t *testing.T) {
	ctx := context.Background()
	r := fixtureResource(t)
	r.definition.Create.Call = func(context.Context, papi.ClientInterface, fixtureModel, map[string]bool) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: &failedBody{text: `{"id":"created-id","name":"configured"}`}}, nil
	}
	config := fixtureModel{Name: types.StringValue("configured")}
	plan := config
	plan.ID = types.StringUnknown()
	plan.Generated = types.StringUnknown()
	out := resource.CreateResponse{State: tfsdk.State{Schema: fixtureSchema(ctx)}}
	r.Create(ctx, resource.CreateRequest{Config: fixtureConfig(t, config), Plan: fixturePlan(t, plan)}, &out)
	if !out.Diagnostics.HasError() {
		t.Fatal("body failure was ignored")
	}
	var actual fixtureModel
	if d := out.State.Get(ctx, &actual); d.HasError() {
		t.Fatal(d)
	}
	if actual.ID.ValueString() != "created-id" || !out.State.Raw.IsFullyKnown() {
		t.Fatal("received identity was lost")
	}
}
