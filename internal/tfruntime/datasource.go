package tfruntime

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
)

type DataSourceDefinition[M any] struct {
	Name       string
	Schema     func(context.Context) schema.Schema
	Validators func(context.Context) []datasource.ConfigValidator
	Read       Operation[M]
}

type dataSource[M any] struct {
	definition DataSourceDefinition[M]
	client     *ClientHolder
}

func NewDataSource[M any](client *ClientHolder, definition DataSourceDefinition[M]) datasource.DataSource {
	return &dataSource[M]{definition: definition, client: client}
}

func (d *dataSource[M]) Metadata(_ context.Context, request datasource.MetadataRequest, response *datasource.MetadataResponse) {
	response.TypeName = request.ProviderTypeName + "_" + d.definition.Name
}

func (d *dataSource[M]) Schema(ctx context.Context, _ datasource.SchemaRequest, response *datasource.SchemaResponse) {
	response.Schema = d.definition.Schema(ctx)
}

func (d *dataSource[M]) ConfigValidators(ctx context.Context) []datasource.ConfigValidator {
	return d.definition.Validators(ctx)
}

func (d *dataSource[M]) Read(ctx context.Context, request datasource.ReadRequest, response *datasource.ReadResponse) {
	var model M
	response.Diagnostics.Append(request.Config.Get(ctx, &model)...)
	if response.Diagnostics.HasError() {
		return
	}
	data, _, err := execute(ctx, d.client, d.definition.Read, model, nil)
	if err != nil {
		operationError(&response.Diagnostics, "read data source", err)
		return
	}
	decoded, err := d.definition.Read.Decode(data, model)
	if err != nil {
		operationError(&response.Diagnostics, "decode data source", err)
		return
	}
	state := tfsdk.State{Schema: response.State.Schema}
	response.Diagnostics.Append(state.Set(ctx, &decoded)...)
	if response.Diagnostics.HasError() {
		return
	}
	for _, field := range d.definition.Read.Fields {
		if field.Mode == "computed" {
			continue
		}
		attributePath := path.Root(field.Name)
		var configured, actual attr.Value
		response.Diagnostics.Append(request.Config.GetAttribute(ctx, attributePath, &configured)...)
		response.Diagnostics.Append(state.GetAttribute(ctx, attributePath, &actual)...)
		if response.Diagnostics.HasError() {
			return
		}
		if !configured.IsNull() && !configured.IsUnknown() && !configured.Equal(actual) {
			response.Diagnostics.AddAttributeError(attributePath, "Data source input changed", "The API response did not preserve this configured lookup input. The response may be missing the requested object's identity or describe a different object.")
		}
	}
	if !response.Diagnostics.HasError() {
		response.State = state
	}
}
