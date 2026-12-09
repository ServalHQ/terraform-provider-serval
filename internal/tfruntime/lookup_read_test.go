package tfruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func alternateLookupFixture(t *testing.T, search func(context.Context, string) (*http.Response, error), get func(context.Context, string) (*http.Response, error)) *dataSource[lookupModel] {
	t.Helper()
	d := lookupFixture(t, search)
	d.definition.Read = Operation[lookupModel]{
		Call: func(ctx context.Context, _ papi.ClientInterface, model lookupModel, _ map[string]bool) (*http.Response, error) {
			return get(ctx, model.ID.ValueString())
		},
		IdentityPath: []string{"data", "id"},
		Fields:       []Field{{Name: "id", Mode: "optional_computed"}, {Name: "app", Mode: "optional_computed"}, {Name: "external", Mode: "optional_computed"}, {Name: "kind", Mode: "optional_computed"}},
		Decode: func(data json.RawMessage, _ lookupModel) (lookupModel, error) {
			var envelope struct {
				Data struct {
					ID       string `json:"id"`
					App      string `json:"appInstanceId"`
					External string `json:"externalId"`
					Kind     string `json:"resourceType"`
				} `json:"data"`
			}
			if err := json.Unmarshal(data, &envelope); err != nil {
				return lookupModel{}, err
			}
			return lookupModel{ID: types.StringValue(envelope.Data.ID), App: types.StringValue(envelope.Data.App), External: types.StringValue(envelope.Data.External), Kind: types.StringValue(envelope.Data.Kind)}, nil
		},
	}
	return d
}

func readAlternateLookup(t *testing.T, ctx context.Context, d *dataSource[lookupModel], config lookupModel, previous *lookupModel) datasource.ReadResponse {
	t.Helper()
	s := schema.Schema{Attributes: map[string]schema.Attribute{}}
	for _, name := range []string{"id", "app", "external", "kind"} {
		s.Attributes[name] = schema.StringAttribute{Optional: true, Computed: true}
	}
	configured := tfsdk.State{Schema: s}
	if diagnostics := configured.Set(ctx, config); diagnostics.HasError() {
		t.Fatal(diagnostics)
	}
	state := configured
	if previous != nil {
		if diagnostics := state.Set(ctx, previous); diagnostics.HasError() {
			t.Fatal(diagnostics)
		}
	}
	response := datasource.ReadResponse{State: state}
	d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: configured.Raw}}, &response)
	if response.Diagnostics.HasError() && !response.State.Raw.Equal(state.Raw) {
		t.Fatal("failed lookup wrote partial state")
	}
	return response
}

func TestAlternateLookupReadsFullObjectAndUsesConfiguration(t *testing.T) {
	var calls []string
	d := alternateLookupFixture(t, func(context.Context, string) (*http.Response, error) {
		calls = append(calls, "search")
		return response(200, `{"data":[`+matchingItem+`]}`), nil
	}, func(_ context.Context, id string) (*http.Response, error) {
		calls = append(calls, "get:"+id)
		return response(200, `{"data":{"id":"canonical","appInstanceId":"app","externalId":"external","resourceType":"get-value"}}`), nil
	})
	ctx := context.Background()
	selectorResult := readAlternateLookup(t, ctx, d, lookupInputs(), nil)
	if selectorResult.Diagnostics.HasError() {
		t.Fatal(selectorResult.Diagnostics)
	}
	var selected lookupModel
	selectorResult.State.Get(ctx, &selected)
	if selected.Kind.ValueString() != "get-value" || selected.ID.ValueString() != "canonical" {
		t.Fatalf("selector mode did not decode full GET: %+v", selected)
	}
	idConfig := lookupModel{ID: types.StringValue("canonical"), App: types.StringNull(), External: types.StringNull(), Kind: types.StringNull()}
	idResult := readAlternateLookup(t, ctx, d, idConfig, &selected)
	if idResult.Diagnostics.HasError() || !idResult.State.Raw.Equal(selectorResult.State.Raw) {
		t.Fatalf("ID route changed output or used selectors from prior state: %v", idResult.Diagnostics)
	}
	selected.ID = types.StringValue("stale-id")
	refreshed := readAlternateLookup(t, ctx, d, lookupInputs(), &selected)
	if refreshed.Diagnostics.HasError() || !refreshed.State.Raw.Equal(selectorResult.State.Raw) {
		t.Fatalf("selector route used the prior ID: %v", refreshed.Diagnostics)
	}
	if !reflect.DeepEqual(calls, []string{"search", "get:canonical", "get:canonical", "search", "get:canonical"}) {
		t.Fatalf("unexpected read operations: %v", calls)
	}
}

func TestAlternateLookupRejectsInvalidConfigurationBeforeAPI(t *testing.T) {
	for _, test := range []struct {
		name  string
		model lookupModel
	}{
		{"missing external", lookupModel{App: types.StringValue("app")}},
		{"unknown external", lookupModel{App: types.StringValue("app"), External: types.StringUnknown()}},
		{"unknown ID", lookupModel{ID: types.StringUnknown()}},
		{"mixed", lookupModel{ID: types.StringValue("id"), Kind: types.StringValue("group")}},
	} {
		t.Run(test.name, func(t *testing.T) {
			unexpected := func(context.Context, string) (*http.Response, error) {
				t.Fatal("invalid configuration reached the API")
				return nil, nil
			}
			d := alternateLookupFixture(t, unexpected, unexpected)
			if result := readAlternateLookup(t, context.Background(), d, test.model, nil); !result.Diagnostics.HasError() {
				t.Fatal("invalid lookup configuration succeeded")
			}
		})
	}
}

func TestAlternateLookupDoesNotPollOrPublishFailedGET(t *testing.T) {
	for _, test := range []struct {
		name, body string
		status     int
	}{
		{"deleted after search", `{}`, 404},
		{"unauthenticated", `{}`, 401},
		{"forbidden", `{}`, 403},
		{"rate limited", `{}`, 429},
		{"unavailable", `{}`, 503},
		{"malformed", `{`, 200},
		{"missing identity", `{"data":{}}`, 200},
		{"different identity", `{"data":{"id":"different"}}`, 200},
		{"changed selector", `{"data":{"id":"canonical","appInstanceId":"other","externalId":"external"}}`, 200},
	} {
		t.Run(test.name, func(t *testing.T) {
			searches, gets := 0, 0
			d := alternateLookupFixture(t, func(context.Context, string) (*http.Response, error) {
				searches++
				return response(200, `{"data":[`+matchingItem+`]}`), nil
			}, func(context.Context, string) (*http.Response, error) {
				gets++
				return response(test.status, test.body), nil
			})
			d.definition.Lookup.GetTimeout = func(context.Context, lookupModel) (time.Duration, diag.Diagnostics) { return time.Minute, nil }
			result := readAlternateLookup(t, context.Background(), d, lookupInputs(), nil)
			if !result.Diagnostics.HasError() || searches != 1 || gets != 1 {
				t.Fatalf("GET failure polled or succeeded: searches=%d gets=%d diagnostics=%v", searches, gets, result.Diagnostics)
			}
		})
	}
}

func TestAlternateLookupReadBudgetIncludesFinalGET(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		searches, gets := 0, 0
		d := alternateLookupFixture(t, func(context.Context, string) (*http.Response, error) {
			searches++
			if searches == 1 {
				return response(200, `{}`), nil
			}
			return response(200, `{"data":[`+matchingItem+`]}`), nil
		}, func(ctx context.Context, _ string) (*http.Response, error) {
			gets++
			<-ctx.Done()
			return nil, fmt.Errorf("GET canceled: %w", ctx.Err())
		})
		d.definition.Lookup.GetTimeout = func(context.Context, lookupModel) (time.Duration, diag.Diagnostics) { return time.Second, nil }
		start := time.Now()
		result := readAlternateLookup(t, context.Background(), d, lookupInputs(), nil)
		if !result.Diagnostics.HasError() || searches != 2 || gets != 1 || time.Since(start) != time.Second {
			t.Fatalf("deadline did not enclose resolution and GET: searches=%d gets=%d duration=%v diagnostics=%v", searches, gets, time.Since(start), result.Diagnostics)
		}
	})
}
