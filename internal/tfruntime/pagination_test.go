package tfruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type listFixtureModel struct {
	Filter types.String `tfsdk:"filter"`
	Items  types.List   `tfsdk:"items"`
}

func listFixture(t *testing.T, call func(context.Context, string) (*http.Response, error)) *dataSource[listFixtureModel] {
	t.Helper()
	client, err := papi.NewClient("https://example.test")
	if err != nil {
		t.Fatal(err)
	}
	holder := &ClientHolder{}
	holder.Set(client)
	return &dataSource[listFixtureModel]{client: holder, definition: DataSourceDefinition[listFixtureModel]{
		Read: Operation[listFixtureModel]{Fields: []Field{{Name: "filter", Mode: "optional"}}, Decode: func(data json.RawMessage, inputs listFixtureModel) (listFixtureModel, error) {
			var envelope struct{ Data []struct{ ID string } }
			if err := json.Unmarshal(data, &envelope); err != nil {
				return inputs, err
			}
			ids := make([]string, 0, len(envelope.Data))
			for _, item := range envelope.Data {
				ids = append(ids, item.ID)
			}
			value, diags := types.ListValueFrom(context.Background(), types.StringType, ids)
			if diags.HasError() {
				return inputs, fmt.Errorf("decode: %v", diags)
			}
			inputs.Items = value
			return inputs, nil
		}},
		Pagination: &Pagination[listFixtureModel]{ItemsPath: []string{"data"}, NextTokenPath: []string{"nextPageToken"}, IdentityPath: []string{"id"}, Call: func(ctx context.Context, _ papi.ClientInterface, model listFixtureModel, _ map[string]bool, token string) (*http.Response, error) {
			if model.Filter.ValueString() != "scope" {
				t.Fatalf("lost input filter: %+v", model)
			}
			return call(ctx, token)
		}},
	}}
}

func TestListReadCompleteStableAndPreservesInputs(t *testing.T) {
	var tokens []string
	d := listFixture(t, func(_ context.Context, token string) (*http.Response, error) {
		tokens = append(tokens, token)
		if token == "" {
			return response(200, `{"data":[{"id":"z"}],"nextPageToken":"opaque /?+=雪"}`), nil
		}
		rows := make([]map[string]string, 1005)
		for i := range rows {
			rows[i] = map[string]string{"id": fmt.Sprintf("a%04d", 1004-i)}
		}
		body, _ := json.Marshal(map[string]any{"data": rows})
		return response(200, string(body)), nil
	})
	result := readListFixture(t, d, context.Background())
	if result.Diagnostics.HasError() {
		t.Fatal(result.Diagnostics)
	}
	var model listFixtureModel
	if diags := result.State.Get(context.Background(), &model); diags.HasError() {
		t.Fatal(diags)
	}
	var ids []string
	model.Items.ElementsAs(context.Background(), &ids, false)
	if len(ids) != 1006 || ids[0] != "a0000" || ids[len(ids)-1] != "z" || model.Filter.ValueString() != "scope" || !reflect.DeepEqual(tokens, []string{"", "opaque /?+=雪"}) {
		t.Fatalf("incomplete/unstable list: count=%d tokens=%v filter=%s", len(ids), tokens, model.Filter)
	}
}

func readListFixture(t *testing.T, d *dataSource[listFixtureModel], ctx context.Context) datasource.ReadResponse {
	t.Helper()
	s := schema.Schema{Attributes: map[string]schema.Attribute{"filter": schema.StringAttribute{Optional: true}, "items": schema.ListAttribute{Computed: true, ElementType: types.StringType}}}
	state := tfsdk.State{Schema: s}
	model := listFixtureModel{Filter: types.StringValue("scope"), Items: types.ListNull(types.StringType)}
	if diags := state.Set(context.Background(), &model); diags.HasError() {
		t.Fatal(diags)
	}
	result := datasource.ReadResponse{State: state}
	d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: state.Raw}}, &result)
	if result.Diagnostics.HasError() && !result.State.Raw.Equal(state.Raw) {
		t.Fatal("failed list read wrote partial state")
	}
	return result
}

func TestListReadEmptyAndFailures(t *testing.T) {
	for _, test := range []struct {
		name    string
		pages   []string
		status  int
		message string
	}{
		{"empty", []string{`{}`}, 200, ""},
		{"null items", []string{`{"data":null,"nextPageToken":null}`}, 200, ""},
		{"empty intermediate page", []string{`{"nextPageToken":"next"}`, `{"data":[]}`}, 200, ""},
		{"invalid root", []string{`[]`}, 200, "invalid list response"},
		{"null root", []string{`null`}, 200, "invalid list response"},
		{"invalid items", []string{`{"data":{}}`}, 200, "must be an array"},
		{"invalid cursor", []string{`{"data":[],"nextPageToken":7}`}, 200, "cursor must be a string"},
		{"invalid identity", []string{`{"data":[{"id":""}]}`}, 200, "invalid list item"},
		{"duplicate", []string{`{"data":[{"id":"a"}],"nextPageToken":"next"}`, `{"data":[{"id":"a"}]}`}, 200, "duplicate object identity"},
		{"cursor cycle", []string{`{"nextPageToken":"next"}`, `{"nextPageToken":"next"}`}, 200, "repeated pagination cursor"},
		{"late HTTP error", []string{`{"data":[{"id":"a"}],"nextPageToken":"next"}`, `{"message":"unavailable"}`}, 503, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			d := listFixture(t, func(_ context.Context, _ string) (*http.Response, error) {
				if calls >= len(test.pages) {
					t.Fatal("unexpected extra page")
				}
				body := test.pages[calls]
				calls++
				status := 200
				if calls == len(test.pages) {
					status = test.status
				}
				return response(status, body), nil
			})
			result := readListFixture(t, d, context.Background())
			if test.message != "" || test.status != 200 {
				if !result.Diagnostics.HasError() || !strings.Contains(fmt.Sprint(result.Diagnostics), test.message) {
					t.Fatalf("wanted failure %q: %v", test.message, result.Diagnostics)
				}
			} else {
				if result.Diagnostics.HasError() {
					t.Fatal(result.Diagnostics)
				}
				var model listFixtureModel
				result.State.Get(context.Background(), &model)
				if model.Items.IsNull() || len(model.Items.Elements()) != 0 {
					t.Fatalf("empty results should be []: %s", model.Items)
				}
			}
		})
	}
}

func TestListReadCancellationBetweenPages(t *testing.T) {
	for _, body := range []string{`{"nextPageToken":"next"}`, `{}`} {
		t.Run(body, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			calls := 0
			d := listFixture(t, func(_ context.Context, _ string) (*http.Response, error) {
				calls++
				cancel()
				return response(200, body), nil
			})
			result := readListFixture(t, d, ctx)
			if calls != 1 || !result.Diagnostics.HasError() {
				t.Fatalf("canceled pagination continued: calls=%d diagnostics=%v", calls, result.Diagnostics)
			}
		})
	}
}

func TestSinglePageListRead(t *testing.T) {
	for _, test := range []struct {
		name, body, message string
		status              int
		count               int
	}{
		{"sorted", `{"data":[{"id":"z"},{"id":"a"}]}`, "", 200, 2},
		{"empty", `{"data":[]}`, "", 200, 0},
		{"null", `{"data":null}`, "", 200, 0},
		{"omitted", `{}`, "", 200, 0},
		{"duplicate", `{"data":[{"id":"a"},{"id":"a"}]}`, "duplicate object identity", 200, 0},
		{"invalid identity", `{"data":[{}]}`, "invalid list item", 200, 0},
		{"malformed collection", `{"data":{}}`, "must be an array", 200, 0},
		{"forbidden", `{"message":"forbidden"}`, "403", 403, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			d := listFixture(t, func(_ context.Context, token string) (*http.Response, error) {
				calls++
				if token != "" || calls != 1 {
					t.Fatalf("single-page collection paginated: token=%q calls=%d", token, calls)
				}
				return response(test.status, test.body), nil
			})
			d.definition.Pagination.SinglePage = true
			d.definition.Pagination.NextTokenPath = nil
			result := readListFixture(t, d, context.Background())
			if test.message != "" {
				if !result.Diagnostics.HasError() || !strings.Contains(fmt.Sprint(result.Diagnostics), test.message) {
					t.Fatalf("want %q, got %v", test.message, result.Diagnostics)
				}
				return
			}
			if result.Diagnostics.HasError() {
				t.Fatal(result.Diagnostics)
			}
			var model listFixtureModel
			result.State.Get(context.Background(), &model)
			var ids []string
			model.Items.ElementsAs(context.Background(), &ids, false)
			if model.Items.IsNull() || len(ids) != test.count || test.count > 0 && !reflect.DeepEqual(ids, []string{"a", "z"}) {
				t.Fatalf("unexpected single-page collection: %v", ids)
			}
		})
	}
}
