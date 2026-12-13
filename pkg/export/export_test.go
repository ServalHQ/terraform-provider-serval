package export_test

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	providerexport "github.com/ServalHQ/terraform-provider-serval/pkg/export"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

func TestOwnershipExportUsesRelationshipResources(t *testing.T) {
	raw, err := os.ReadFile("../../internal/directgen/testdata/resources.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatal(err)
	}
	const ownerID = "00000000-0000-4000-8000-000000000014"
	var parents, relationships []providerexport.Resource
	for i, subject := range []struct{ kind, subjectType string }{
		{providerexport.ResourceTypeAppInstance, "ACCESS_RELATIONSHIP_SUBJECT_TYPE_APP_INSTANCE"},
		{providerexport.ResourceTypeAppResource, "ACCESS_RELATIONSHIP_SUBJECT_TYPE_RESOURCE"},
		{providerexport.ResourceTypeAppResourceRole, "ACCESS_RELATIONSHIP_SUBJECT_TYPE_ENTITLEMENT"},
	} {
		var parent map[string]any
		if err := json.Unmarshal(fixtures[strings.TrimPrefix(subject.kind, "serval_")], &parent); err != nil {
			t.Fatal(err)
		}
		data := parent["data"].(map[string]any)
		relationship := map[string]any{
			"id":        fmt.Sprintf("00000000-0000-4000-8000-%012d", 20+i),
			"subjectId": data["id"], "subjectType": subject.subjectType,
			"targetId": ownerID, "targetType": "ACCESS_RELATIONSHIP_TARGET_TYPE_USER",
			"relationshipType": "ACCESS_RELATIONSHIP_TYPE_OWNER", "createdAt": "2026-01-01T00:00:00Z",
		}
		if subject.kind != providerexport.ResourceTypeAppInstance {
			parent["owners"] = []any{relationship}
		}
		parentJSON, err := json.Marshal(parent)
		if err != nil {
			t.Fatal(err)
		}
		state, config, err := providerexport.GenerateForSingleResource(subject.kind, "parent", parentJSON)
		if err != nil {
			t.Fatal(err)
		}
		var attributes map[string]any
		if err := json.Unmarshal(state, &attributes); err != nil {
			t.Fatal(err)
		}
		if subject.kind == providerexport.ResourceTypeAppInstance {
			owners := attributes["owners"].(map[string]any)
			if !reflect.DeepEqual(owners["user_ids"], []any{ownerID}) {
				t.Fatalf("app owner projection lost: %s", state)
			}
		} else {
			owners := attributes["owners"].([]any)
			if len(owners) != 1 || owners[0].(map[string]any)["target_id"] != ownerID || owners[0].(map[string]any)["id"] != relationship["id"] {
				t.Fatalf("%s owner projection lost: %s", subject.kind, state)
			}
		}
		file, diags := hclsyntax.ParseConfig([]byte(config), "parent.tf", hcl.InitialPos)
		if diags.HasErrors() {
			t.Fatal(diags.Error())
		}
		if _, exists := file.Body.(*hclsyntax.Body).Blocks[0].Body.Attributes["owners"]; exists {
			t.Fatalf("%s exports a competing owner writer:\n%s", subject.kind, config)
		}
		relationshipJSON, err := json.Marshal(map[string]any{"data": relationship})
		if err != nil {
			t.Fatal(err)
		}
		parents = append(parents, providerexport.Resource{Type: subject.kind, Name: "parent", RawJSON: parentJSON})
		relationships = append(relationships, providerexport.Resource{Type: providerexport.ResourceTypeAccessRelationship, Name: fmt.Sprintf("owner_%d", i), RawJSON: relationshipJSON})
	}
	for _, batch := range [][]providerexport.Resource{parents, append(slices.Clone(parents), relationships...)} {
		result, err := providerexport.Generate(batch, providerexport.DefaultOptions())
		if err != nil {
			t.Fatal(err)
		}
		file, diags := hclsyntax.ParseConfig([]byte(result.HCL), "export.tf", hcl.InitialPos)
		if diags.HasErrors() {
			t.Fatal(diags.Error())
		}
		var state struct{ Resources []json.RawMessage }
		if err := json.Unmarshal(result.StateJSON, &state); err != nil {
			t.Fatal(err)
		}
		blocks := file.Body.(*hclsyntax.Body).Blocks
		if len(blocks) != len(batch) || len(state.Resources) != len(batch) {
			t.Fatalf("export must contain exactly the supplied resources: HCL=%d state=%d supplied=%d", len(blocks), len(state.Resources), len(batch))
		}
		for _, block := range blocks {
			if _, exists := block.Body.Attributes["owners"]; exists {
				t.Fatalf("parent owner configuration leaked into mixed export:\n%s", result.HCL)
			}
			if block.Labels[0] == providerexport.ResourceTypeAccessRelationship {
				target, diags := block.Body.Attributes["target_id"].Expr.Value(nil)
				if diags.HasErrors() || target.AsString() != ownerID {
					t.Fatalf("relationship target was not preserved: %s", result.HCL)
				}
			}
		}
	}
	description, ok := providerexport.DescribeResourceType(providerexport.ResourceTypeAccessRelationship)
	if !ok {
		t.Fatal("access relationships are not exportable")
	}
	for field, kinds := range map[string][]string{
		"subject_id": {providerexport.ResourceTypeAppInstance, providerexport.ResourceTypeAppResource, providerexport.ResourceTypeAppResourceRole, providerexport.ResourceTypeWorkspace},
		"target_id":  {"serval_user", providerexport.ResourceTypeGroup},
	} {
		if !slices.ContainsFunc(description.References, func(ref providerexport.ReferenceDescription) bool {
			return slices.Equal(ref.Path, []string{field}) && slices.Equal(ref.ResourceTypes, kinds) && ref.TargetAttribute == "id"
		}) {
			t.Fatalf("relationship %s reference metadata missing: %+v", field, description.References)
		}
	}
}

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
