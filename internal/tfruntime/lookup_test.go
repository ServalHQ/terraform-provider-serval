package tfruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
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

type lookupModel struct {
	ID       types.String `tfsdk:"id"`
	App      types.String `tfsdk:"app"`
	External types.String `tfsdk:"external"`
	Kind     types.String `tfsdk:"kind"`
}

func lookupInputs() lookupModel {
	return lookupModel{ID: types.StringNull(), App: types.StringValue("app"), External: types.StringValue("external"), Kind: types.StringNull()}
}

func lookupFixture(t *testing.T, call func(context.Context, string) (*http.Response, error)) *dataSource[lookupModel] {
	t.Helper()
	client, err := papi.NewClient("https://example.test")
	if err != nil {
		t.Fatal(err)
	}
	holder := &ClientHolder{}
	holder.Set(client)
	return &dataSource[lookupModel]{client: holder, definition: DataSourceDefinition[lookupModel]{
		Read: Operation[lookupModel]{
			Decode: func(data json.RawMessage, inputs lookupModel) (lookupModel, error) {
				id, err := identity(data, []string{"id"})
				inputs.ID = types.StringValue(id)
				return inputs, err
			},
			Fields: []Field{{Name: "id", Mode: "computed"}, {Name: "app", Mode: "required"}, {Name: "external", Mode: "required"}, {Name: "kind", Mode: "optional"}},
		},
		Pagination: &Pagination[lookupModel]{ItemsPath: []string{"data"}, NextTokenPath: []string{"nextPageToken"}, IdentityPath: []string{"id"},
			Call: func(ctx context.Context, _ papi.ClientInterface, _ lookupModel, _ map[string]bool, token string) (*http.Response, error) {
				return call(ctx, token)
			},
		},
		Lookup: &Lookup[lookupModel]{
			Identity: "id", GetIdentity: func(m lookupModel) types.String { return m.ID },
			SetIdentity: func(m *lookupModel, id types.String) { m.ID = id },
			Required:    []string{"app", "external"},
			Selectors: []Selector[lookupModel]{
				{Attribute: "app", Path: []string{"appInstanceId"}, Value: func(m lookupModel) types.String { return m.App }},
				{Attribute: "external", Path: []string{"externalId"}, Value: func(m lookupModel) types.String { return m.External }},
				{Attribute: "kind", Path: []string{"resourceType"}, Value: func(m lookupModel) types.String { return m.Kind }},
			}, NotFoundMessage: "Wait for upstream synchronization and check the source configuration."},
	}}
}

const matchingItem = `{"id":"canonical","appInstanceId":"app","externalId":"external","resourceType":"group"}`

func TestLookupExactMatchAndIsolation(t *testing.T) {
	var tokens []string
	d := lookupFixture(t, func(_ context.Context, token string) (*http.Response, error) {
		tokens = append(tokens, token)
		if token == "" {
			return response(200, `{"data":[{"id":"wrong-app","appInstanceId":"other","externalId":"external","resourceType":"group"},{"id":"wrong-type","appInstanceId":"app","externalId":"external","resourceType":"user"},{"id":"wrong-external","appInstanceId":"app","externalId":"External","resourceType":"group"}],"nextPageToken":"page-2"}`), nil
		}
		return response(200, `{"data":[`+matchingItem+`]}`), nil
	})
	inputs := lookupInputs()
	inputs.Kind = types.StringValue("group")
	data, err := d.readLookup(context.Background(), inputs, false)
	if err != nil || string(data) != matchingItem || !reflect.DeepEqual(tokens, []string{"", "page-2"}) {
		t.Fatalf("lookup result=%s err=%v tokens=%v", data, err, tokens)
	}
}

func TestLookupRejectsInvalidAndAmbiguousResponses(t *testing.T) {
	for _, test := range []struct {
		name, want string
		pages      []string
	}{
		{"absent", "No object exactly matches", []string{`{}`}},
		{"invalid JSON", "invalid list response", []string{`{`}},
		{"invalid root", "invalid list response", []string{`[]`}},
		{"invalid collection", "must be an array", []string{`{"data":{}}`}},
		{"invalid identity", "invalid list item", []string{`{"data":[{"id":null}]}`}},
		{"missing selector", "invalid external selector", []string{`{"data":[{"id":"a","appInstanceId":"other"}]}`}},
		{"malformed selector", "invalid app selector", []string{`{"data":[{"id":"a","appInstanceId":1,"externalId":"external"}]}`}},
		{"duplicate", "duplicate object identity", []string{`{"data":[` + matchingItem + `],"nextPageToken":"second"}`, `{"data":[` + matchingItem + `]}`}},
		{"repeated cursor", "repeated pagination cursor", []string{`{"nextPageToken":"second"}`, `{"nextPageToken":"second"}`}},
		{"ambiguous across pages", "lookup is ambiguous", []string{`{"data":[` + matchingItem + `],"nextPageToken":"second"}`, `{"data":[{"id":"other","appInstanceId":"app","externalId":"external","resourceType":"user"}],"nextPageToken":"never-fetched"}`}},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			d := lookupFixture(t, func(context.Context, string) (*http.Response, error) {
				if calls >= len(test.pages) {
					t.Fatal("lookup fetched an extra page or polled an error")
				}
				body := test.pages[calls]
				calls++
				return response(200, body), nil
			})
			_, err := d.readLookup(context.Background(), lookupInputs(), test.name != "absent")
			if err == nil || !strings.Contains(err.Error(), test.want) || calls != len(test.pages) {
				t.Fatalf("calls=%d err=%v want=%q", calls, err, test.want)
			}
		})
	}
}

func TestLookupDoesNotPollHTTPFailures(t *testing.T) {
	for _, status := range []int{400, 401, 403, 404, 408, 429, 500, 503} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			calls := 0
			d := lookupFixture(t, func(context.Context, string) (*http.Response, error) {
				calls++
				return response(status, `{"private":"do not disclose"}`), nil
			})
			_, err := d.readLookup(context.Background(), lookupInputs(), true)
			if err == nil || calls != 1 || strings.Contains(err.Error(), "disclose") {
				t.Fatalf("HTTP failure polled/leaked: calls=%d err=%v", calls, err)
			}
		})
	}
}

func TestLookupDelayedAvailabilityResetsPages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var tokens []string
		d := lookupFixture(t, func(_ context.Context, token string) (*http.Response, error) {
			tokens = append(tokens, token)
			switch len(tokens) {
			case 1, 3:
				return response(200, `{"nextPageToken":"second"}`), nil
			case 2:
				return response(200, `{}`), nil
			default:
				return response(200, `{"data":[`+matchingItem+`]}`), nil
			}
		})
		start := time.Now()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		data, err := d.readLookup(ctx, lookupInputs(), true)
		if err != nil || string(data) != matchingItem || time.Since(start) != 500*time.Millisecond || !reflect.DeepEqual(tokens, []string{"", "second", "", "second"}) {
			t.Fatalf("unexpected poll: data=%s err=%v duration=%v tokens=%v", data, err, time.Since(start), tokens)
		}
	})
}

func TestLookupWaitDeadlineAndCancellation(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		t.Run(fmt.Sprint(canceled), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				if canceled {
					time.AfterFunc(time.Second, cancel)
				}
				calls := 0
				d := lookupFixture(t, func(context.Context, string) (*http.Response, error) { calls++; return response(200, `{}`), nil })
				_, err := d.readLookup(ctx, lookupInputs(), true)
				want := context.DeadlineExceeded
				if canceled {
					want = context.Canceled
				}
				if !errors.Is(err, want) || calls > 3 || !strings.Contains(err.Error(), "source configuration") {
					t.Fatalf("unexpected wait result calls=%d err=%v", calls, err)
				}
			})
		})
	}
}

func TestLookupReadBudgetIncludesEveryPage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		d := lookupFixture(t, func(ctx context.Context, token string) (*http.Response, error) {
			calls++
			if token == "" {
				return response(200, `{"data":[`+matchingItem+`],"nextPageToken":"second"}`), nil
			}
			<-ctx.Done()
			return nil, ctx.Err()
		})
		d.definition.Lookup.GetTimeout = func(context.Context, lookupModel) (time.Duration, diag.Diagnostics) { return time.Second, nil }
		s := schema.Schema{Attributes: map[string]schema.Attribute{"id": schema.StringAttribute{Computed: true}, "app": schema.StringAttribute{Required: true}, "external": schema.StringAttribute{Required: true}, "kind": schema.StringAttribute{Optional: true}}}
		state := tfsdk.State{Schema: s}
		if diags := state.Set(context.Background(), lookupInputs()); diags.HasError() {
			t.Fatal(diags)
		}
		result := datasource.ReadResponse{State: state}
		start := time.Now()
		d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: state.Raw}}, &result)
		if !result.Diagnostics.HasError() || calls != 2 || time.Since(start) != time.Second || !result.State.Raw.Equal(state.Raw) {
			t.Fatalf("deadline did not enclose pagination or partial state escaped: calls=%d diag=%v", calls, result.Diagnostics)
		}
	})
}
