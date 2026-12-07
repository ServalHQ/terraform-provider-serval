package export_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	providerexport "github.com/ServalHQ/terraform-provider-serval/pkg/export"
)

func TestWorkspaceOwnedGroupExport(t *testing.T) {
	const workspaceID = "00000000-0000-4000-8000-000000000010"
	raw := json.RawMessage(`{"data":{"id":"00000000-0000-4000-8000-000000000011","name":"Workspace group","configurationTeamId":"` + workspaceID + `","managerTeamIds":["00000000-0000-4000-8000-000000000012","` + workspaceID + `"],"userIds":[]}}`)
	state, hcl, err := providerexport.GenerateForSingleResource(providerexport.ResourceTypeGroup, "test", raw)
	if err != nil {
		t.Fatal(err)
	}
	var attributes map[string]json.RawMessage
	if err = json.Unmarshal(state, &attributes); err != nil {
		t.Fatal(err)
	}
	if string(attributes["manager_workspace_id"]) != `"`+workspaceID+`"` {
		t.Fatalf("exported group lost its owning workspace: %s", state)
	}
	if !strings.Contains(hcl, `manager_workspace_id = "`+workspaceID+`"`) {
		t.Fatalf("exported group configuration lost its owning workspace:\n%s", hcl)
	}
	if strings.Contains(hcl, "configuration_workspace_id") || strings.Contains(hcl, "manager_workspace_ids") {
		t.Fatalf("computed ownership fields leaked into configuration:\n%s", hcl)
	}
	description, ok := providerexport.DescribeResourceType(providerexport.ResourceTypeGroup)
	if !ok {
		t.Fatal("group export description missing")
	}
	if !slices.ContainsFunc(description.References, func(ref providerexport.ReferenceDescription) bool {
		return slices.Equal(ref.Path, []string{"manager_workspace_id"}) &&
			slices.Equal(ref.ResourceTypes, []string{providerexport.ResourceTypeWorkspace}) && ref.TargetAttribute == "id"
	}) {
		t.Fatalf("owning workspace cannot be resolved as an export reference: %+v", description.References)
	}
}

func TestPublicDescriptions(t *testing.T) {
	for _, kind := range providerexport.SupportedResourceTypes() {
		description, ok := providerexport.DescribeResourceType(kind)
		if _, err := json.Marshal(description); err != nil {
			t.Fatalf("invalid JSON metadata for %s: %v", kind, err)
		}
		if !ok || description.Type != kind || description.IdentityAttribute != "id" || description.Read.Method != "GET" || description.Read.OperationID == "" {
			t.Fatalf("incomplete %s: %+v", kind, description)
		}
		foundID := false
		for _, input := range description.Read.Inputs {
			if input.In == "path" && input.Attribute == "id" {
				foundID = true
			}
		}
		if !foundID {
			t.Fatalf("missing read ID for %s", kind)
		}
	}
	role, _ := providerexport.DescribeResourceType(providerexport.ResourceTypeAppResourceRole)
	ownerField := slices.IndexFunc(role.Read.ResponseFields, func(field providerexport.ReadField) bool {
		return field.Attribute == "owners" && field.FromRoot && reflect.DeepEqual(field.Path, []string{"owners"})
	})
	if ownerField < 0 {
		t.Fatal("owner envelope metadata lost")
	}
	want := []string{"provisioning_method", "linked_roles", "linked_role_ids", "*"}
	linked := slices.IndexFunc(role.References, func(ref providerexport.ReferenceDescription) bool {
		return reflect.DeepEqual(ref.Path, want) && reflect.DeepEqual(ref.ResourceTypes, []string{"serval_app_resource_role"})
	})
	if linked < 0 {
		t.Fatalf("nested reference lost: %+v", role.References)
	}
	workflow, _ := providerexport.DescribeResourceType(providerexport.ResourceTypeWorkflow)
	if !reflect.DeepEqual(workflow.Read.ResponsePath, []string{"publishedConfiguration", "data"}) || workflow.ContentFields[0].PathPattern != "workflow_content/{slug}/src/index.ts" {
		t.Fatalf("published artifact metadata lost: %+v", workflow)
	}
	if _, ok := providerexport.DescribeResourceType("serval_user"); ok {
		t.Fatal("data-source-only user registered for managed export")
	}
	role.References[linked].Path[0] = "mutated"
	role.References[linked].ResourceTypes[0] = "mutated"
	role.Read.ResponseFields[ownerField].Path[0] = "mutated"
	again, _ := providerexport.DescribeResourceType(providerexport.ResourceTypeAppResourceRole)
	if !reflect.DeepEqual(again.References[linked].Path, want) || again.Read.ResponseFields[ownerField].Path[0] != "owners" {
		t.Fatal("caller mutated the shared registry")
	}
}
