package tfgen_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient"
	"github.com/ServalHQ/terraform-provider-serval/internal/generatedtf/datasources/user"
	"github.com/ServalHQ/terraform-provider-serval/internal/generatedtf/resources/custom_service"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestGeneratedBindingsUseExistingClientAndTransport(t *testing.T) {
	type request struct {
		method, path, authorization string
		body                        map[string]json.RawMessage
	}
	requests := make(chan request, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured := request{method: r.Method, path: r.URL.EscapedPath(), authorization: r.Header.Get("Authorization")}
		if r.Body != nil {
			data, _ := io.ReadAll(r.Body)
			if len(data) > 0 {
				if err := json.Unmarshal(data, &captured.body); err != nil {
					t.Errorf("invalid request JSON: %v", err)
				}
			}
		}
		requests <- captured
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "/users/") {
			io.WriteString(w, `{"data":{"id":"user-1","email":"terraform@example.test","firstName":"Terraform","department":"Engineering","role":"USER_ROLE_ORG_MEMBER"}}`)
		} else {
			io.WriteString(w, `{"data":{"id":"service-1","teamId":"workspace-1","name":"Internal API","domain":"internal.example.test","scopedId":"csvc_example"}}`)
		}
	}))
	defer server.Close()
	client, err := apiclient.New(apiclient.Config{BaseURL: server.URL + "/prefix/", BearerToken: "test-token"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	model := custom_service.Model{WorkspaceID: types.StringValue("workspace-1"), Name: types.StringValue("Internal API"), Domain: types.StringValue("internal.example.test")}
	response, err := custom_service.Create(ctx, client.PAPI, model, nil)
	if err != nil {
		t.Fatal(err)
	}
	body := responseBody(t, response)
	created, err := custom_service.DecodeCreate(body, model)
	if err != nil || created.ID.ValueString() != "service-1" || created.WorkspaceID.ValueString() != "workspace-1" {
		t.Fatalf("create response conversion: %#v, %v", created, err)
	}
	captured := <-requests
	if captured.method != "POST" || captured.path != "/prefix/v2/custom-services" || captured.authorization != "Bearer test-token" || len(captured.body) != 3 {
		t.Fatalf("unexpected create request: %#v", captured)
	}
	if string(captured.body["teamId"]) != `"workspace-1"` || captured.body["workspace_id"] != nil || captured.body["id"] != nil || captured.body["scopedId"] != nil {
		t.Fatalf("request field mapping or omission is wrong: %#v", captured.body)
	}
	response, err = custom_service.Update(ctx, client.PAPI, created, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := custom_service.DecodeUpdate(responseBody(t, response), created); err != nil {
		t.Fatal(err)
	}
	captured = <-requests
	if captured.method != "PUT" || captured.path != "/prefix/v2/custom-services/service-1" || captured.body["id"] != nil || captured.body["teamId"] != nil {
		t.Fatalf("unexpected update request: %#v", captured)
	}
	response, err = custom_service.Read(ctx, client.PAPI, created, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := custom_service.DecodeRead(responseBody(t, response), created); err != nil {
		t.Fatal(err)
	}
	if captured = <-requests; captured.method != "GET" || captured.path != "/prefix/v2/custom-services/service-1" {
		t.Fatalf("unexpected read request: %#v", captured)
	}
	response, err = custom_service.Delete(ctx, client.PAPI, created, nil)
	if err != nil {
		t.Fatal(err)
	}
	responseBody(t, response)
	if captured = <-requests; captured.method != "DELETE" || captured.path != "/prefix/v2/custom-services/service-1" {
		t.Fatalf("unexpected delete request: %#v", captured)
	}
	userInput := user.Model{ID: types.StringValue("user id?#")}
	response, err = user.Read(ctx, client.PAPI, userInput, nil)
	if err != nil {
		t.Fatal(err)
	}
	readUser, err := user.DecodeRead(responseBody(t, response), userInput)
	if err != nil || readUser.Department.ValueString() != "Engineering" || readUser.FirstName.ValueString() != "Terraform" || !readUser.DeactivatedAt.IsNull() {
		t.Fatalf("user response conversion: %#v, %v", readUser, err)
	}
	if captured = <-requests; captured.method != "GET" || captured.path != "/prefix/v2/users/user%20id%3F%23" {
		t.Fatalf("generated client did not own URL escaping: %#v", captured)
	}
}

func TestGeneratedMutationsRejectInvalidInputsBeforeHTTP(t *testing.T) {
	ctx := context.Background()
	valid := custom_service.Model{WorkspaceID: types.StringValue("workspace-1"), Name: types.StringValue("service"), Domain: types.StringValue("example.test")}
	for _, test := range []struct {
		name, field string
		change      func(*custom_service.Model)
	}{
		{"unknown", "name", func(model *custom_service.Model) { model.Name = types.StringUnknown() }},
		{"missing", "workspace_id", func(model *custom_service.Model) { model.WorkspaceID = types.StringNull() }},
		{"empty", "domain", func(model *custom_service.Model) { model.Domain = types.StringValue("") }},
		{"optional_unknown", "scoped_id", func(model *custom_service.Model) { model.ScopedID = types.StringUnknown() }},
	} {
		t.Run(test.name, func(t *testing.T) {
			model := valid
			test.change(&model)
			if _, err := custom_service.Create(ctx, nil, model, nil); err == nil || !strings.Contains(err.Error(), test.field) {
				t.Fatalf("bad input reached client or lost attribute diagnostic: %v", err)
			}
		})
	}
	if _, err := custom_service.Create(ctx, nil, valid, map[string]bool{"scoped_id": true}); err == nil || !strings.Contains(err.Error(), "null") {
		t.Fatalf("explicit null should follow catalog null policy: %v", err)
	}
	if _, err := user.Read(ctx, nil, user.Model{}, nil); err == nil {
		t.Fatal("missing data-source ID reached client")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := custom_service.Create(canceled, nil, valid, nil); err != context.Canceled {
		t.Fatalf("cancellation was lost: %v", err)
	}
}

func TestGeneratedReadConversionRejectsMalformedViews(t *testing.T) {
	for _, raw := range []string{`{}`, `{"data":null}`, `{"data":[]}`, `{"data":"private-response"}`, `{"data":{"id":false}}`, `{invalid`} {
		if _, err := user.DecodeRead([]byte(raw), user.Model{}); err == nil || strings.Contains(err.Error(), "private-response") {
			t.Fatalf("invalid response accepted or disclosed: %s: %v", raw, err)
		}
	}
	prior := user.Model{ID: types.StringValue("old-id"), DeactivatedAt: types.StringValue("old-date")}
	next, err := user.DecodeRead([]byte(`{"data":{"id":"new-id"}}`), prior)
	if err != nil || !next.DeactivatedAt.IsNull() || next.ID.ValueString() != "new-id" {
		t.Fatalf("missing computed output retained stale state: %#v, %v", next, err)
	}
}

func responseBody(t *testing.T, response *http.Response) []byte {
	t.Helper()
	defer response.Body.Close()
	if err := apiclient.CheckResponse(response); err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return body
}
