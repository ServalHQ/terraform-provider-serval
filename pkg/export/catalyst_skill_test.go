package export_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/generatedtf/resources/skill"
	providerexport "github.com/ServalHQ/terraform-provider-serval/pkg/export"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/zclconf/go-cty/cty"
)

func TestCatalystSkillExportPreservesKindAndPublishedContent(t *testing.T) {
	const content = "# Review workflow changes\nKeep ${workflow} and %{if enabled} as literal instructions.\n"
	const workspaceID = "00000000-0000-4000-8000-000000000010"
	raw, err := json.Marshal(map[string]any{
		"data": map[string]any{
			"id": "00000000-0000-4000-8000-000000000011", "teamId": workspaceID,
			"scopedId": "skill_abcdefghijklmnopqrstuv", "skillType": "SKILL_TYPE_CATALYST",
			"name": "Unpublished edit", "description": "Unpublished description", "content": "Unpublished instructions",
		},
		"publishedConfiguration": map[string]any{"data": map[string]any{
			"name": "Review workflow changes", "description": "Use before publishing a workflow.", "content": content,
			"skillType": "SKILL_TYPE_CATALYST", "shouldAlwaysUse": false,
			"channelFilter": map[string]any{"channels": []string{}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	attributes, config, err := providerexport.GenerateForSingleResource(providerexport.ResourceTypeSkill, "catalyst", raw)
	if err != nil {
		t.Fatal(err)
	}
	file, diagnostics := hclsyntax.ParseConfig([]byte(config), "skill.tf", hcl.InitialPos)
	if diagnostics.HasErrors() {
		t.Fatal(diagnostics.Error())
	}
	blocks := file.Body.(*hclsyntax.Body).Blocks
	if len(blocks) != 1 || blocks[0].Type != "resource" || len(blocks[0].Labels) != 2 || blocks[0].Labels[0] != providerexport.ResourceTypeSkill || blocks[0].Labels[1] != "catalyst" {
		t.Fatalf("unexpected skill configuration:\n%s", config)
	}
	body := blocks[0].Body
	for name, want := range map[string]string{
		"skill_type": "SKILL_TYPE_CATALYST", "content": content,
		"name": "Review workflow changes", "description": "Use before publishing a workflow.", "workspace_id": workspaceID,
	} {
		attribute, ok := body.Attributes[name]
		if !ok {
			t.Fatalf("export omitted %s:\n%s", name, config)
		}
		value, diagnostics := attribute.Expr.Value(nil)
		if diagnostics.HasErrors() || value.Type() != cty.String || value.AsString() != want {
			t.Fatalf("export changed %s: value=%#v diagnostics=%s", name, value, diagnostics.Error())
		}
	}
	for _, name := range []string{"id", "scoped_id", "is_published", "has_unpublished_changes"} {
		if _, ok := body.Attributes[name]; ok {
			t.Fatalf("export wrote non-configurable %s:\n%s", name, config)
		}
	}

	ctx := context.Background()
	model, err := skill.DecodeRead(raw, skill.Model{})
	if err != nil {
		t.Fatal(err)
	}
	wantState := tfsdk.State{Schema: skill.Schema(ctx)}
	if diagnostics := wantState.Set(ctx, model); diagnostics.HasError() {
		t.Fatal(diagnostics)
	}
	gotState, err := tftypes.ValueFromJSON(attributes, wantState.Schema.Type().TerraformType(ctx))
	if err != nil {
		t.Fatal(err)
	}
	if !gotState.Equal(wantState.Raw) {
		t.Fatalf("exported state differs from the generated resource read: %s", attributes)
	}
}
