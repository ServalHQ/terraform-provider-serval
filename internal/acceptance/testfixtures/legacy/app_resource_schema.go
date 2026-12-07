// Frozen v0.26.0 schema: migration tests must not evolve with the current catalog.

package legacy

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
)

func AppResourceSchema(ctx context.Context) schema.Schema {
	return schema.Schema{
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Description:   "The ID of the resource.",
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"app_instance_id": schema.StringAttribute{
				Description:   "The ID of the app instance.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Description: "The name of the resource.",
				Required:    true,
			},
			"resource_type": schema.StringAttribute{
				Description: "The type of the resource.",
				Required:    true,
			},
			"description": schema.StringAttribute{
				Description: "A description of the resource.",
				Optional:    true,
			},
			"external_id": schema.StringAttribute{
				Description: "The external ID of the resource (optional).",
				Optional:    true,
			},
		},
	}
}
