package skill

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

// Guidances were renamed to skills. serval_guidance, data.serval_guidance and
// data.serval_guidances keep working as deprecated aliases of the skill
// resource and data sources: same schema, same API calls, same state.
//
// To switch without recreating anything (Terraform 1.8+):
//
//	moved {
//	  from = serval_guidance.example
//	  to   = serval_skill.example
//	}
const (
	legacyResourceType = "serval_guidance"

	resourceDeprecation = "serval_guidance is deprecated. Use serval_skill instead: rename the resource block and add " +
		"`moved { from = serval_guidance.<name>  to = serval_skill.<name> }` so Terraform keeps the existing skill."
	dataSourceDeprecation = "data.serval_guidance is deprecated. Use data.serval_skill instead; it takes the same arguments."
	listSourceDeprecation = "data.serval_guidances is deprecated. Use data.serval_skills instead; it takes the same arguments."
)

// ---- resource ----

var _ resource.ResourceWithMoveState = (*SkillResource)(nil)

func NewLegacyGuidanceResource() resource.Resource {
	return &LegacyGuidanceResource{}
}

type LegacyGuidanceResource struct {
	SkillResource
}

func (r *LegacyGuidanceResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_guidance"
}

func (r *LegacyGuidanceResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = legacyResourceSchema(ctx)
}

func legacyResourceSchema(ctx context.Context) schema.Schema {
	s := ResourceSchema(ctx)
	s.DeprecationMessage = resourceDeprecation
	s.Description = "**Deprecated:** " + resourceDeprecation
	s.MarkdownDescription = s.Description
	return s
}

// MoveState lets a `moved` block turn a serval_guidance into a serval_skill.
// The schemas are identical, so the state carries over as is.
func (r *SkillResource) MoveState(ctx context.Context) []resource.StateMover {
	source := legacyResourceSchema(ctx)
	return []resource.StateMover{{
		SourceSchema: &source,
		StateMover: func(ctx context.Context, req resource.MoveStateRequest, resp *resource.MoveStateResponse) {
			if req.SourceTypeName != legacyResourceType || !isServalProvider(req.SourceProviderAddress) {
				return
			}
			if req.SourceState == nil {
				return
			}
			var data SkillModel
			resp.Diagnostics.Append(req.SourceState.Get(ctx, &data)...)
			if resp.Diagnostics.HasError() {
				return
			}
			resp.Diagnostics.Append(resp.TargetState.Set(ctx, data)...)
		},
	}}
}

// isServalProvider matches registry.terraform.io/servalhq/serval and the same
// name on any other registry host (e.g. an OpenTofu mirror).
func isServalProvider(addr string) bool {
	return strings.HasSuffix(strings.ToLower(addr), "/servalhq/serval")
}

// ---- data sources ----

func NewLegacyGuidanceDataSource() datasource.DataSource {
	return &LegacyGuidanceDataSource{}
}

type LegacyGuidanceDataSource struct {
	SkillDataSource
}

func (d *LegacyGuidanceDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_guidance"
}

func (d *LegacyGuidanceDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = DataSourceSchema(ctx)
	resp.Schema.DeprecationMessage = dataSourceDeprecation
	resp.Schema.Description = "**Deprecated:** " + dataSourceDeprecation
	resp.Schema.MarkdownDescription = resp.Schema.Description
}

func NewLegacyGuidancesDataSource() datasource.DataSource {
	return &LegacyGuidancesDataSource{}
}

type LegacyGuidancesDataSource struct {
	SkillsDataSource
}

func (d *LegacyGuidancesDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_guidances"
}

func (d *LegacyGuidancesDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = ListDataSourceSchema(ctx)
	resp.Schema.DeprecationMessage = listSourceDeprecation
	resp.Schema.Description = "**Deprecated:** " + listSourceDeprecation
	resp.Schema.MarkdownDescription = resp.Schema.Description
}
