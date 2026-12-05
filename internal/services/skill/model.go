// File generated from our OpenAPI spec by Stainless. See CONTRIBUTING.md for details.

package skill

import (
	"github.com/ServalHQ/terraform-provider-serval/internal/apijson"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type SkillDataEnvelope struct {
	Data SkillModel `json:"data"`
}

type SkillModel struct {
	ID                    types.String `tfsdk:"id" json:"id,computed"`
	TeamID                types.String `tfsdk:"team_id" json:"teamId,required"`
	Content               types.String `tfsdk:"content" json:"content,required"`
	Name                  types.String `tfsdk:"name" json:"name,required"`
	Description           types.String `tfsdk:"description" json:"description,optional"`
	IsPublished           types.Bool   `tfsdk:"is_published" json:"isPublished,computed_optional"`
	ShouldAlwaysUse       types.Bool   `tfsdk:"should_always_use" json:"shouldAlwaysUse,computed_optional"`
	HasUnpublishedChanges types.Bool   `tfsdk:"has_unpublished_changes" json:"hasUnpublishedChanges,computed"`
}

func (m SkillModel) MarshalJSON() (data []byte, err error) {
	return apijson.MarshalRoot(m)
}

func (m SkillModel) MarshalJSONForUpdate(state SkillModel) (data []byte, err error) {
	return apijson.MarshalForUpdate(m, state)
}
