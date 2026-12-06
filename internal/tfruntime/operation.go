package tfruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient"
	"github.com/ServalHQ/terraform-provider-serval/internal/apiclient/papi"
	"github.com/ServalHQ/terraform-provider-serval/internal/apijson"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
)

type Field struct {
	Name       string
	Mode       string
	Omitted    string
	Null       string
	HasDefault bool
}

type Operation[M any] struct {
	Call         func(context.Context, papi.ClientInterface, M, map[string]bool) (*http.Response, error)
	Decode       func(json.RawMessage, M) (M, error)
	IdentityPath []string
	Fields       []Field
}

func execute[M any](ctx context.Context, holder *ClientHolder, operation Operation[M], model M, presence map[string]bool) (json.RawMessage, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}
	if operation.Call == nil {
		return nil, 0, errors.New("API operation is not configured")
	}
	client, err := holder.Get()
	if err != nil {
		return nil, 0, err
	}
	response, err := operation.Call(ctx, client, model, presence)
	if response != nil && response.Body != nil {
		defer response.Body.Close()
	}
	if err != nil {
		return nil, 0, err
	}
	if err := apiclient.CheckResponse(response); err != nil {
		status := 0
		if response != nil {
			status = response.StatusCode
		}
		return nil, status, err
	}
	if response.Body == nil {
		return nil, response.StatusCode, nil
	}
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return data, response.StatusCode, errors.New("could not read API response")
	}
	return data, response.StatusCode, nil
}

func identity(data json.RawMessage, location []string) (string, error) {
	if len(location) == 0 {
		return "", errors.New("API response has no configured identity mapping")
	}
	raw, found, err := apijson.GetPath(data, location)
	if err != nil || !found {
		return "", errors.New("API response is missing resource identity")
	}
	var id string
	if err := json.Unmarshal(raw, &id); err != nil || id == "" {
		return "", errors.New("API response contains an invalid resource identity")
	}
	return id, nil
}

func inputPresence(ctx context.Context, config tfsdk.Config, plan tfsdk.Plan, state *tfsdk.State, fields []Field) (map[string]bool, diag.Diagnostics) {
	result := map[string]bool{}
	var diagnostics diag.Diagnostics
	for _, field := range fields {
		if field.Mode == "computed" {
			continue
		}
		var configured attr.Value
		diagnostics.Append(config.GetAttribute(ctx, path.Root(field.Name), &configured)...)
		if diagnostics.HasError() {
			return nil, diagnostics
		}
		present := !configured.IsNull()
		if !present && field.HasDefault {
			var planned attr.Value
			diagnostics.Append(plan.GetAttribute(ctx, path.Root(field.Name), &planned)...)
			if diagnostics.HasError() {
				return nil, diagnostics
			}
			present = !planned.IsNull()
		}
		if !present && field.Mode == "optional" && state != nil && field.Omitted != "clear" {
			var previous attr.Value
			diagnostics.Append(state.GetAttribute(ctx, path.Root(field.Name), &previous)...)
			if diagnostics.HasError() {
				return nil, diagnostics
			}
			if !previous.IsNull() {
				if field.Null == "clear" || field.Null == "send" {
					present = true
				} else {
					diagnostics.AddAttributeError(path.Root(field.Name), "Field cannot be removed", "The public API has no configured clearing behavior for this field. Keep its previous value or use a supported explicit empty value.")
				}
			}
		}
		result[field.Name] = present
	}
	return result, diagnostics
}

func operationError(diagnostics *diag.Diagnostics, action string, err error) {
	diagnostics.AddError("Unable to "+action, fmt.Sprintf("The Serval API operation could not be completed: %s", err))
}
