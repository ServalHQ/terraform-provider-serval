package acceptance

import (
	"context"
	"slices"
	"testing"

	generatedpolicy "github.com/ServalHQ/terraform-provider-serval/internal/generatedtf/resources/access_policy"
	generatedapp "github.com/ServalHQ/terraform-provider-serval/internal/generatedtf/resources/app_instance"
	generatedresource "github.com/ServalHQ/terraform-provider-serval/internal/generatedtf/resources/app_resource"
	generatedgroup "github.com/ServalHQ/terraform-provider-serval/internal/generatedtf/resources/group"
	generatedworkflow "github.com/ServalHQ/terraform-provider-serval/internal/generatedtf/resources/workflow"
	legacypolicy "github.com/ServalHQ/terraform-provider-serval/internal/services/access_policy"
	legacyapp "github.com/ServalHQ/terraform-provider-serval/internal/services/app_instance"
	legacyresource "github.com/ServalHQ/terraform-provider-serval/internal/services/app_resource"
	legacygroup "github.com/ServalHQ/terraform-provider-serval/internal/services/group"
	legacyworkflow "github.com/ServalHQ/terraform-provider-serval/internal/services/workflow"
	"github.com/ServalHQ/terraform-provider-serval/internal/tfruntime"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestCatalogLegacyStateUpgrades(t *testing.T) {
	ctx := context.Background()
	for _, test := range []struct {
		name     string
		legacy   func(context.Context) schema.Schema
		current  func(*tfruntime.ClientHolder) resource.Resource
		raw      string
		renames  map[string]string
		removals []string
		sets     []string
	}{
		{
			name: "app_instance", legacy: legacyapp.ResourceSchema, current: generatedapp.NewResource,
			raw:     `{"id":"11111111-1111-4111-8111-111111111111","team_id":"workspace-1","service":"okta","custom_service_id":null,"external_service_instance_id":"example.okta.com","name":"Example","default_access_policy_id":"policy-1","access_requests_enabled":false}`,
			renames: map[string]string{"team_id": "workspace_id"},
		},
		{
			name: "app_resource", legacy: legacyresource.ResourceSchema, current: generatedresource.NewResource,
			raw: `{"id":"22222222-2222-4222-8222-222222222222","app_instance_id":"app-1","name":"Example","resource_type":"group","description":"Description","external_id":"external-1"}`,
		},
		{
			name: "access_policy", legacy: legacypolicy.ResourceSchema, current: generatedpolicy.NewResource,
			raw:     `{"id":"33333333-3333-4333-8333-333333333333","team_id":"workspace-1","name":"Example","description":"Description","max_access_minutes":60,"recommended_access_minutes":30,"require_business_justification":true}`,
			renames: map[string]string{"team_id": "workspace_id"},
		},
		{
			name: "group", legacy: legacygroup.ResourceSchema, current: generatedgroup.NewResource,
			raw:  `{"id":"44444444-4444-4444-8444-444444444444","name":"Example","user_ids":["second-user","first-user"],"created_at":"2026-01-01T00:00:00Z","deleted_at":null,"organization_id":"org-1"}`,
			sets: []string{"user_ids"},
		},
		{
			name: "workflow", legacy: legacyworkflow.ResourceSchema, current: generatedworkflow.NewResource,
			raw:      `{"id":"55555555-5555-4555-8555-555555555555","team_id":"workspace-1","name":"Example","content":"workflow code","description":"Description","execution_scope":"TEAM_PRIVATE","tag_ids":["tag-1"],"is_published":true,"require_form_confirmation":true,"has_unpublished_changes":true}`,
			renames:  map[string]string{"team_id": "workspace_id"},
			removals: []string{"execution_scope", "tag_ids", "is_published", "has_unpublished_changes"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			previous := test.legacy(ctx)
			old, err := tftypes.ValueFromJSON([]byte(test.raw), previous.Type().TerraformType(ctx))
			if err != nil {
				t.Fatalf("invalid legacy state fixture: %v", err)
			}
			current := test.current(nil)
			var currentSchema resource.SchemaResponse
			current.Schema(ctx, resource.SchemaRequest{}, &currentSchema)
			var upgraded tftypes.Value
			if currentSchema.Schema.Version == previous.Version {
				upgraded, err = tftypes.ValueFromJSON([]byte(test.raw), currentSchema.Schema.Type().TerraformType(ctx))
				if err != nil {
					t.Fatalf("compatible schema could not decode prior state: %v", err)
				}
			} else {
				upgrader, exists := current.(resource.ResourceWithUpgradeState).UpgradeState(ctx)[previous.Version]
				if !exists {
					t.Fatalf("missing upgrader for legacy schema version %d", previous.Version)
				}
				var response resource.UpgradeStateResponse
				upgrader.StateUpgrader(ctx, resource.UpgradeStateRequest{RawState: &tfprotov6.RawState{JSON: []byte(test.raw)}}, &response)
				if response.Diagnostics.HasError() {
					t.Fatal(response.Diagnostics)
				}
				upgraded = response.State.Raw
			}
			var oldValues, newValues map[string]tftypes.Value
			if err := old.As(&oldValues); err != nil {
				t.Fatal(err)
			}
			if err := upgraded.As(&newValues); err != nil {
				t.Fatal(err)
			}
			for name, expected := range oldValues {
				if slices.Contains(test.removals, name) {
					if _, exists := newValues[name]; exists {
						t.Errorf("retired field %q remains in state", name)
					}
					continue
				}
				target := name
				if renamed, exists := test.renames[name]; exists {
					target = renamed
					if _, exists := newValues[name]; exists {
						t.Errorf("renamed field %q remains in state", name)
					}
				}
				if slices.Contains(test.sets, name) {
					var members []tftypes.Value
					if err := expected.As(&members); err != nil {
						t.Fatal(err)
					}
					slices.Reverse(members)
					expected = tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, members)
				}
				actual, exists := newValues[target]
				if !exists || !actual.Equal(expected) {
					t.Errorf("state field %q was not preserved as %q: got %s, want %s", name, target, actual, expected)
				}
			}
		})
	}
}
