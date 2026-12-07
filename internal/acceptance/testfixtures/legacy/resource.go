package legacy

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// NewStateResource writes frozen prior-version state without retaining a legacy API client.
func NewStateResource(name string, prior schema.Schema, state string) resource.Resource {
	return &stateResource{name: name, schema: prior, state: state}
}

type stateResource struct {
	name   string
	schema schema.Schema
	state  string
}

func (r *stateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.name
}

func (r *stateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = r.schema
}

func (r *stateResource) Create(ctx context.Context, _ resource.CreateRequest, resp *resource.CreateResponse) {
	state, err := tftypes.ValueFromJSON([]byte(r.state), r.schema.Type().TerraformType(ctx))
	if err != nil {
		resp.Diagnostics.AddError("Invalid legacy state fixture", err.Error())
		return
	}
	resp.State.Raw = state
}

func (r *stateResource) Read(_ context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	resp.State = req.State
}

func (r *stateResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Unexpected legacy update", "The fixture only establishes prior-version state for migration.")
}

func (r *stateResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.State.RemoveResource(ctx)
}
