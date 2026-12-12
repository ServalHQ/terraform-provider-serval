package tfruntime

import (
	"context"
	"fmt"
	"net/http"

	"github.com/ServalHQ/terraform-provider-serval/internal/importpath"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

type ResourceDefinition[M any] struct {
	Name        string
	Schema      func(context.Context) schema.Schema
	Validators  func(context.Context) []resource.ConfigValidator
	Identity    string
	GetIdentity func(M) types.String
	SetIdentity func(*M, types.String)
	Import      func(string) (M, diag.Diagnostics)
	Version     int64
	Upgrades    map[int64]StateUpgrade
	Create      Operation[M]
	Read        Operation[M]
	Update      Operation[M]
	Delete      Operation[M]
}

type managedResource[M any] struct {
	definition ResourceDefinition[M]
	client     *ClientHolder
}

func NewResource[M any](client *ClientHolder, definition ResourceDefinition[M]) resource.Resource {
	return &managedResource[M]{definition: definition, client: client}
}

func (r *managedResource[M]) Metadata(_ context.Context, request resource.MetadataRequest, response *resource.MetadataResponse) {
	response.TypeName = request.ProviderTypeName + "_" + r.definition.Name
}

func (r *managedResource[M]) Schema(ctx context.Context, _ resource.SchemaRequest, response *resource.SchemaResponse) {
	response.Schema = r.currentSchema(ctx)
}

func (r *managedResource[M]) currentSchema(ctx context.Context) schema.Schema {
	result := r.definition.Schema(ctx)
	result.Version = r.definition.Version
	if attribute, ok := result.Attributes[r.definition.Identity].(schema.StringAttribute); ok {
		attribute.PlanModifiers = append(attribute.PlanModifiers, stringplanmodifier.UseStateForUnknown())
		result.Attributes[r.definition.Identity] = attribute
	}
	return result
}

func (r *managedResource[M]) ConfigValidators(ctx context.Context) []resource.ConfigValidator {
	return r.definition.Validators(ctx)
}

func (r *managedResource[M]) Create(ctx context.Context, request resource.CreateRequest, response *resource.CreateResponse) {
	response.State.RemoveResource(ctx)
	var model M
	response.Diagnostics.Append(request.Plan.Get(ctx, &model)...)
	if response.Diagnostics.HasError() {
		return
	}
	presence, diagnostics := inputPresence(ctx, request.Config, request.Plan, nil, r.definition.Create.Fields)
	response.Diagnostics.Append(diagnostics...)
	if response.Diagnostics.HasError() {
		return
	}
	data, status, err := execute(ctx, r.client, r.definition.Create, model, presence)
	if err != nil {
		if status >= 200 && status < 300 {
			if id, identityErr := identity(data, r.definition.Create.IdentityPath); identityErr == nil {
				r.definition.SetIdentity(&model, types.StringValue(id))
				checkpoint(ctx, &response.State, model, &response.Diagnostics)
				operationError(&response.Diagnostics, "read create response; its identity has been retained", err)
				return
			}
		}
		response.Diagnostics.AddError("Unable to create resource", fmt.Sprintf("The Serval API operation could not be completed: %s. If the request reached the service, the resource may exist. Inspect the service and import an existing object before retrying creation.", err))
		return
	}
	id, err := identity(data, r.definition.Create.IdentityPath)
	if err != nil {
		response.Diagnostics.AddError("Resource identity was not returned", "The create request succeeded, but its response did not provide a valid identity. The resource may exist. Inspect the service and import it before retrying creation.")
		return
	}
	r.definition.SetIdentity(&model, types.StringValue(id))
	checkpoint(ctx, &response.State, model, &response.Diagnostics)
	if response.Diagnostics.HasError() {
		return
	}
	decoded, err := r.definition.Create.Decode(data, model)
	if err != nil {
		operationError(&response.Diagnostics, "decode created resource; its identity has been retained", err)
		return
	}
	checkpoint(ctx, &response.State, decoded, &response.Diagnostics)
	if response.Diagnostics.HasError() {
		return
	}
	refreshed, _, err := r.read(ctx, decoded)
	if err != nil {
		operationError(&response.Diagnostics, "read created resource; its identity has been retained", err)
		return
	}
	response.Diagnostics.Append(response.State.Set(ctx, &refreshed)...)
}

func (r *managedResource[M]) Read(ctx context.Context, request resource.ReadRequest, response *resource.ReadResponse) {
	response.State = request.State
	var model M
	response.Diagnostics.Append(request.State.Get(ctx, &model)...)
	if response.Diagnostics.HasError() {
		return
	}
	refreshed, status, err := r.read(ctx, model)
	if status == http.StatusNotFound {
		response.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		operationError(&response.Diagnostics, "read resource", err)
		return
	}
	response.Diagnostics.Append(response.State.Set(ctx, &refreshed)...)
}

func (r *managedResource[M]) Update(ctx context.Context, request resource.UpdateRequest, response *resource.UpdateResponse) {
	response.State = request.State
	var model, previous M
	response.Diagnostics.Append(request.Plan.Get(ctx, &model)...)
	response.Diagnostics.Append(request.State.Get(ctx, &previous)...)
	if response.Diagnostics.HasError() {
		return
	}
	r.definition.SetIdentity(&model, r.definition.GetIdentity(previous))
	presence, diagnostics := inputPresence(ctx, request.Config, request.Plan, &request.State, r.definition.Update.Fields)
	response.Diagnostics.Append(diagnostics...)
	if response.Diagnostics.HasError() {
		return
	}
	data, _, err := execute(ctx, r.client, r.definition.Update, model, presence)
	if err != nil {
		operationError(&response.Diagnostics, "update resource", err)
		return
	}
	decoded, err := r.definition.Update.Decode(data, model)
	if err != nil {
		operationError(&response.Diagnostics, "decode updated resource; previous state has been retained", err)
		return
	}
	if err := r.checkIdentity(decoded, r.definition.GetIdentity(previous).ValueString()); err != nil {
		operationError(&response.Diagnostics, "decode updated resource", err)
		return
	}
	checkpoint(ctx, &response.State, decoded, &response.Diagnostics)
	if response.Diagnostics.HasError() {
		return
	}
	refreshed, _, err := r.read(ctx, decoded)
	if err != nil {
		operationError(&response.Diagnostics, "read updated resource; its identity has been retained", err)
		return
	}
	response.Diagnostics.Append(response.State.Set(ctx, &refreshed)...)
}

func (r *managedResource[M]) Delete(ctx context.Context, request resource.DeleteRequest, response *resource.DeleteResponse) {
	response.State = request.State
	var model M
	response.Diagnostics.Append(request.State.Get(ctx, &model)...)
	if response.Diagnostics.HasError() {
		return
	}
	_, status, err := execute(ctx, r.client, r.definition.Delete, model, nil)
	if status != http.StatusNotFound && err != nil {
		operationError(&response.Diagnostics, "delete resource", err)
		return
	}
	response.State.RemoveResource(ctx)
}

func (r *managedResource[M]) ImportState(ctx context.Context, request resource.ImportStateRequest, response *resource.ImportStateResponse) {
	if r.definition.Import != nil {
		model, diagnostics := r.definition.Import(request.ID)
		response.Diagnostics.Append(diagnostics...)
		if response.Diagnostics.HasError() {
			return
		}
		r.importModel(ctx, model, response)
		return
	}
	var id string
	response.Diagnostics.Append(importpath.ParseImportID(request.ID, "<"+r.definition.Identity+">", &id)...)
	if response.Diagnostics.HasError() {
		return
	}
	if id == "" {
		response.Diagnostics.AddError("Invalid import identity", "The import identity must not be empty.")
		return
	}
	var model M
	r.definition.SetIdentity(&model, types.StringValue(id))
	r.importModel(ctx, model, response)
}

func (r *managedResource[M]) importModel(ctx context.Context, model M, response *resource.ImportStateResponse) {
	refreshed, _, err := r.read(ctx, model)
	if err != nil {
		operationError(&response.Diagnostics, "import resource", err)
		return
	}
	response.Diagnostics.Append(response.State.Set(ctx, &refreshed)...)
}

func (r *managedResource[M]) read(ctx context.Context, model M) (M, int, error) {
	var empty M
	id := r.definition.GetIdentity(model)
	if id.IsNull() || id.IsUnknown() || id.ValueString() == "" {
		return empty, 0, fmt.Errorf("resource identity is missing")
	}
	data, status, err := execute(ctx, r.client, r.definition.Read, model, nil)
	if err != nil {
		return empty, status, err
	}
	result, err := r.definition.Read.Decode(data, model)
	if err != nil {
		return empty, status, err
	}
	if err := r.checkIdentity(result, id.ValueString()); err != nil {
		return empty, status, err
	}
	return result, status, nil
}

func (r *managedResource[M]) checkIdentity(model M, expected string) error {
	actual := r.definition.GetIdentity(model)
	if actual.IsNull() || actual.IsUnknown() || actual.ValueString() == "" || actual.ValueString() != expected {
		return fmt.Errorf("API response did not preserve the requested resource identity")
	}
	return nil
}

func checkpoint[M any](ctx context.Context, state *tfsdk.State, model M, diagnostics *diag.Diagnostics) {
	diagnostics.Append(state.Set(ctx, &model)...)
	if diagnostics.HasError() {
		return
	}
	// An error response may retain known identity, but Terraform state cannot contain unknown planned values.
	raw, err := tftypes.Transform(state.Raw, func(_ *tftypes.AttributePath, value tftypes.Value) (tftypes.Value, error) {
		if !value.IsKnown() {
			return tftypes.NewValue(value.Type(), nil), nil
		}
		return value, nil
	})
	if err != nil {
		diagnostics.AddError("Unable to retain resource state", "The resource identity was received, but its recovery state could not be encoded.")
		return
	}
	state.Raw = raw
}
