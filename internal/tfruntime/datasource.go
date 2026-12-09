package tfruntime

import (
	"context"
	"encoding/json"
	"errors"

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
	Pagination *Pagination[M]
	Lookup     *Lookup[M]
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
	wait := false
	if lookup := d.definition.Lookup; lookup != nil && lookup.GetTimeout != nil {
		duration, diagnostics := lookup.GetTimeout(ctx, model)
		response.Diagnostics.Append(diagnostics...)
		if response.Diagnostics.HasError() {
			return
		}
		if duration < 0 {
			response.Diagnostics.AddAttributeError(path.Root("timeouts"), "Invalid read timeout", "The read timeout must not be negative. Omit it or use zero for one immediate lookup.")
			return
		}
		if duration > 0 {
			wait = true
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, duration)
			defer cancel()
		}
	}
	var data json.RawMessage
	var err error
	if d.definition.Lookup != nil {
		var expectedID string
		model, expectedID, err = d.resolveLookupIdentity(ctx, model, wait)
		if err == nil {
			data, _, err = execute(ctx, d.client, d.definition.Read, model, nil)
		}
		if err == nil {
			var actualID string
			actualID, err = identity(data, d.definition.Read.IdentityPath)
			if err == nil && actualID != expectedID {
				err = errors.New("GET response identity does not match the requested lookup identity")
			}
		}
	} else {
		data, err = d.read(ctx, model)
	}
	if err != nil {
		operationError(&response.Diagnostics, "read data source", err)
		return
	}
	d.setState(ctx, request, response, model, data)
}

func (d *dataSource[M]) setState(ctx context.Context, request datasource.ReadRequest, response *datasource.ReadResponse, model M, data []byte) {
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
