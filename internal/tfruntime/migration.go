package tfruntime

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func (r *managedResource[M]) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	result := map[int64]resource.StateUpgrader{}
	for version, renames := range r.definition.Upgrades {
		result[version] = resource.StateUpgrader{StateUpgrader: func(ctx context.Context, request resource.UpgradeStateRequest, response *resource.UpgradeStateResponse) {
			if request.RawState == nil || len(request.RawState.JSON) == 0 {
				response.Diagnostics.AddError("Unable to upgrade resource state", "The previous state must be available as JSON.")
				return
			}
			raw, err := upgradeState(ctx, request.RawState.JSON, r.currentSchema(ctx), renames)
			if err != nil {
				response.Diagnostics.AddError("Unable to upgrade resource state", err.Error())
				return
			}
			response.State.Raw = raw
		}}
	}
	return result
}

func upgradeState(ctx context.Context, data []byte, current schema.Schema, renames map[string]string) (tftypes.Value, error) {
	var values map[string]json.RawMessage
	if err := json.Unmarshal(data, &values); err != nil || values == nil {
		return tftypes.Value{}, fmt.Errorf("previous state must be a JSON object")
	}
	for old, name := range renames {
		value, exists := values[old]
		if !exists {
			return tftypes.Value{}, fmt.Errorf("previous state is missing attribute %q", old)
		}
		if _, exists := values[name]; exists {
			return tftypes.Value{}, fmt.Errorf("state upgrade would overwrite attribute %q", name)
		}
		values[name] = value
		delete(values, old)
	}
	for name := range current.Attributes {
		if _, exists := values[name]; !exists {
			values[name] = json.RawMessage("null")
		}
	}
	for name := range values {
		if _, exists := current.Attributes[name]; !exists {
			return tftypes.Value{}, fmt.Errorf("previous attribute %q has no state migration mapping", name)
		}
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return tftypes.Value{}, fmt.Errorf("state upgrade could not encode attributes")
	}
	result, err := tftypes.ValueFromJSON(encoded, current.Type().TerraformType(ctx))
	if err != nil {
		return tftypes.Value{}, fmt.Errorf("upgraded state does not match the current resource schema")
	}
	return result, nil
}
