// File generated from our OpenAPI spec by Stainless. See CONTRIBUTING.md for details.

package skill

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
)

var _ resource.ResourceWithConfigValidators = (*SkillResource)(nil)

func ResourceSchema(ctx context.Context) schema.Schema {
	return schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "The ID of the skill.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"team_id": schema.StringAttribute{
				Description:   "The ID of the team.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"content": schema.StringAttribute{
				Description: "The content of the skill.",
				Required:    true,
			},
			"name": schema.StringAttribute{
				Description: "The name of the skill.",
				Required:    true,
			},
			"description": schema.StringAttribute{
				Description: "A description of the skill.",
				Optional:    true,
			},
			"is_published": schema.BoolAttribute{
				Description: "Whether to publish the skill after creation (optional).",
				Computed:    true,
				Optional:    true,
			},
			"should_always_use": schema.BoolAttribute{
				Description: "Whether this skill should always be used (optional, defaults to false).",
				Computed:    true,
				Optional:    true,
			},
		"has_unpublished_changes": schema.BoolAttribute{
			Description: "Whether there are unpublished changes to the skill (computed by server).",
			Computed:    true,
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
	},
	}
}

func (r *SkillResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = ResourceSchema(ctx)
}

func (r *SkillResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{}
}
