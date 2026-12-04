// File generated from our OpenAPI spec by Stainless. See CONTRIBUTING.md for details.

package skill

import (
	"context"

	"github.com/ServalHQ/terraform-provider-serval/internal/customfield"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

var _ datasource.DataSourceWithConfigValidators = (*SkillsDataSource)(nil)

func ListDataSourceSchema(ctx context.Context) schema.Schema {
	return schema.Schema{
		Attributes: map[string]schema.Attribute{
			"team_id": schema.StringAttribute{
				Description: "The ID of the team.",
				Optional:    true,
			},
			"max_items": schema.Int64Attribute{
				Description: "Max items to fetch, default: 1000",
				Optional:    true,
				Validators: []validator.Int64{
					int64validator.AtLeast(0),
				},
			},
			"items": schema.ListNestedAttribute{
				Description: "The items returned by the data source",
				Computed:    true,
				CustomType:  customfield.NewNestedObjectListType[SkillsItemsDataSourceModel](ctx),
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Description: "The ID of the skill.",
							Computed:    true,
						},
						"content": schema.StringAttribute{
							Description: "The content of the skill.",
							Computed:    true,
						},
						"description": schema.StringAttribute{
							Description: "A description of the skill.",
							Computed:    true,
						},
						"has_unpublished_changes": schema.BoolAttribute{
							Description: "Whether there are unpublished changes to the skill (computed by server).",
							Computed:    true,
						},
						"is_published": schema.BoolAttribute{
							Description: "Whether the skill is published. Set to true to publish the skill.",
							Computed:    true,
						},
						"name": schema.StringAttribute{
							Description: "The name of the skill.",
							Computed:    true,
						},
						"should_always_use": schema.BoolAttribute{
							Description: "Whether this skill should always be used (skipping LLM selection).",
							Computed:    true,
						},
						"team_id": schema.StringAttribute{
							Description: "The ID of the team that the skill belongs to.",
							Computed:    true,
						},
					},
				},
			},
		},
	}
}

func (d *SkillsDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = ListDataSourceSchema(ctx)
}

func (d *SkillsDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{}
}
