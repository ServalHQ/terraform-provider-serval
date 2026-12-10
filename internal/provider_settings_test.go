package internal

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestProviderSettingsPrecedence(t *testing.T) {
	for key, value := range map[string]string{
		"SERVAL_BASE_URL": "https://environment.invalid/", "SERVAL_CLIENT_ID": "environment-client",
		"SERVAL_CLIENT_SECRET": "environment-secret", "SERVAL_BEARER_TOKEN": "environment-token",
	} {
		t.Setenv(key, value)
	}
	config, diags := resolveProviderSettings(ServalProviderModel{})
	if diags.HasError() || config.BaseURL != "https://environment.invalid/" || config.ClientID != "environment-client" || config.ClientSecret != "environment-secret" || config.BearerToken != "environment-token" {
		t.Fatalf("environment settings were not resolved: %v", diags)
	}
	config, diags = resolveProviderSettings(ServalProviderModel{
		BaseURL: types.StringValue("https://configured.invalid/"), ClientID: types.StringValue("configured-client"),
		ClientSecret: types.StringValue("configured-secret"), BearerToken: types.StringValue(""),
	})
	if diags.HasError() || config.BaseURL != "https://configured.invalid/" || config.ClientID != "configured-client" || config.ClientSecret != "configured-secret" || config.BearerToken != "" {
		t.Fatalf("configured values did not override environment: %v", diags)
	}
}

func TestProviderRegistrationBeforeConfiguration(t *testing.T) {
	ctx := context.Background()
	p := NewProvider("test")()
	resources := p.Resources(ctx)
	sources := p.DataSources(ctx)
	if len(resources) != 14 || len(sources) != 32 {
		t.Fatalf("registrations: %d resources, %d data sources", len(resources), len(sources))
	}
	seen := map[string]bool{}
	for _, factory := range resources {
		r := factory()
		var metadata resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "serval"}, &metadata)
		if seen[metadata.TypeName] {
			t.Fatalf("duplicate registration %s", metadata.TypeName)
		}
		seen[metadata.TypeName] = true
		var schema resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &schema)
		if schema.Diagnostics.HasError() {
			t.Fatal(schema.Diagnostics)
		}
		if metadata.TypeName == "serval_custom_service" {
			if schema.Schema.Version != 1 || schema.Schema.Attributes["workspace_id"] == nil || schema.Schema.Attributes["team_id"] != nil {
				t.Fatal("custom service did not use the generated schema")
			}
		}
	}
	for _, name := range []string{
		"access_policy", "access_profile", "access_profile_grant", "access_relationship", "app_instance", "app_resource",
		"app_resource_role", "approval_procedure", "custom_service", "form", "group", "skill", "workflow", "workspace",
	} {
		if !seen["serval_"+name] {
			t.Errorf("missing managed resource %s", name)
		}
	}
	seen = map[string]bool{}
	for _, factory := range sources {
		d := factory()
		var metadata datasource.MetadataResponse
		d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "serval"}, &metadata)
		if seen[metadata.TypeName] {
			t.Fatalf("duplicate registration %s", metadata.TypeName)
		}
		seen[metadata.TypeName] = true
		var schema datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &schema)
		if schema.Diagnostics.HasError() {
			t.Fatal(schema.Diagnostics)
		}
		if metadata.TypeName == "serval_user" && (!schema.Schema.Attributes["id"].IsRequired() || schema.Schema.Attributes["find_one_by"] != nil) {
			t.Fatal("user data source did not use the generated known-ID schema")
		}
	}
	for _, name := range []string{
		"access_policy", "access_profile", "access_profile_grant", "access_relationship", "access_request", "app_instance", "app_resource",
		"app_resource_role", "approval_procedure", "custom_service", "form", "group", "skill", "user", "workflow", "workflow_run", "workspace",
		"access_policies", "access_relationships", "app_instances", "app_resources", "app_resource_roles", "custom_services", "groups", "users", "workflows", "workspaces",
		"skills", "forms", "access_profiles", "access_profile_grants", "approval_procedures",
	} {
		if !seen["serval_"+name] {
			t.Errorf("missing data source %s", name)
		}
	}
	attributes := ProviderSchema(ctx).Attributes
	if attributes["prefetch_for_teams"] != nil || attributes["prefetch_cache_path"] != nil {
		t.Fatal("legacy prefetch settings remain available")
	}
}

func TestProviderKnownBearerIgnoresUnusedUnknownCredentials(t *testing.T) {
	for _, name := range []string{"SERVAL_BASE_URL", "SERVAL_CLIENT_ID", "SERVAL_CLIENT_SECRET", "SERVAL_BEARER_TOKEN"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	model := ServalProviderModel{
		BearerToken: types.StringValue("configured-token"),
		ClientID:    types.StringUnknown(), ClientSecret: types.StringUnknown(),
	}
	config, diagnostics := resolveProviderSettings(model)
	if diagnostics.HasError() || config.BearerToken != "configured-token" {
		t.Fatalf("unused unknown credentials prevented bearer authentication: %v", diagnostics)
	}
	model.BearerToken = types.StringNull()
	_, diagnostics = resolveProviderSettings(model)
	if !diagnostics.HasError() {
		t.Fatal("unknown required credentials were accepted")
	}
}

func TestProviderClientsAreIsolatedAndResetOnFailure(t *testing.T) {
	for _, name := range []string{"SERVAL_BASE_URL", "SERVAL_CLIENT_ID", "SERVAL_CLIENT_SECRET", "SERVAL_BEARER_TOKEN"} {
		t.Setenv(name, "")
	}
	ctx := context.Background()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("User-Agent"), "terraform-provider-serval/test Terraform/1.11.4") {
			t.Errorf("missing provider/CLI user-agent: %q", r.Header.Get("User-Agent"))
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"data":{"id":"user-1","name":%q}}`, r.Header.Get("Authorization"))
	}))
	defer server.Close()
	first, second := &ServalProvider{version: "test"}, &ServalProvider{version: "test"}
	for index, p := range []*ServalProvider{first, second} {
		var response provider.ConfigureResponse
		p.Configure(ctx, provider.ConfigureRequest{TerraformVersion: "1.11.4", Config: providerConfig(t, map[string]interface{}{
			"base_url": server.URL, "bearer_token": fmt.Sprintf("token-%d", index),
		})}, &response)
		if response.Diagnostics.HasError() {
			t.Fatal(response.Diagnostics)
		}
		client, err := p.client.Get()
		if err != nil {
			t.Fatal(err)
		}
		result, err := client.SvrelayPublicv2PublicAPIServiceV2GetUser(ctx, "user-1")
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(result.Body)
		result.Body.Close()
		if err != nil || !strings.Contains(string(body), fmt.Sprintf("Bearer token-%d", index)) {
			t.Fatalf("provider client cross-talk: %s, %v", body, err)
		}
	}
	var failed provider.ConfigureResponse
	first.Configure(ctx, provider.ConfigureRequest{Config: providerConfig(t, map[string]interface{}{"base_url": "invalid", "bearer_token": "token"})}, &failed)
	if !failed.Diagnostics.HasError() {
		t.Fatal("invalid configuration accepted")
	}
	if _, err := first.client.Get(); err == nil {
		t.Fatal("failed configuration retained prior credentials")
	}
	if _, err := second.client.Get(); err != nil {
		t.Fatalf("other provider instance was reset: %v", err)
	}
}

func TestProviderClientCredentialsOverrideEnvironmentBearer(t *testing.T) {
	t.Setenv("SERVAL_BEARER_TOKEN", "environment-token-must-not-be-used")
	clientID := t.Name() + t.TempDir()
	var exchanges atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v2/auth/token":
			exchanges.Add(1)
			if id, secret, ok := r.BasicAuth(); !ok || id != clientID || secret != "configured-secret" {
				t.Error("token exchange did not receive resolved credentials")
			}
			io.WriteString(w, `{"access_token":"exchanged-token","expires_in":3600,"token_type":"Bearer"}`)
		case "/v2/users/user-1":
			if r.Header.Get("Authorization") != "Bearer exchanged-token" {
				t.Errorf("unexpected Authorization header")
			}
			io.WriteString(w, `{"data":{"id":"user-1","name":"Test"}}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	p := &ServalProvider{version: "test"}
	var response provider.ConfigureResponse
	p.Configure(context.Background(), provider.ConfigureRequest{Config: providerConfig(t, map[string]interface{}{
		"base_url": server.URL, "bearer_token": "", "client_id": clientID, "client_secret": "configured-secret",
	})}, &response)
	if response.Diagnostics.HasError() {
		t.Fatal(response.Diagnostics)
	}
	client, err := p.client.Get()
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		result, err := client.SvrelayPublicv2PublicAPIServiceV2GetUser(context.Background(), "user-1")
		if err != nil {
			t.Fatal(err)
		}
		result.Body.Close()
	}
	if exchanges.Load() != 1 {
		t.Fatalf("token exchanges = %d", exchanges.Load())
	}
}

func providerConfig(t *testing.T, values map[string]interface{}) tfsdk.Config {
	t.Helper()
	schema := ProviderSchema(context.Background())
	attributeTypes := schema.Type().TerraformType(context.Background()).(tftypes.Object).AttributeTypes
	attributes := make(map[string]tftypes.Value, len(attributeTypes))
	for name, valueType := range attributeTypes {
		attributes[name] = tftypes.NewValue(valueType, values[name])
	}
	return tfsdk.Config{Schema: schema, Raw: tftypes.NewValue(tftypes.Object{AttributeTypes: attributeTypes}, attributes)}
}
