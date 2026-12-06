package tfruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

type StateUpgrade struct {
	Renames     map[string]string
	Moves       map[string]string
	JSONDecodes [][]string
	Removals    []string
}

func (r *managedResource[M]) UpgradeState(ctx context.Context) map[int64]resource.StateUpgrader {
	result := map[int64]resource.StateUpgrader{}
	for version, upgrade := range r.definition.Upgrades {
		result[version] = resource.StateUpgrader{StateUpgrader: func(ctx context.Context, request resource.UpgradeStateRequest, response *resource.UpgradeStateResponse) {
			if request.RawState == nil || len(request.RawState.JSON) == 0 {
				response.Diagnostics.AddError("Unable to upgrade resource state", "The previous state must be available as JSON.")
				return
			}
			raw, err := upgradeState(ctx, request.RawState.JSON, r.currentSchema(ctx), upgrade)
			if err != nil {
				response.Diagnostics.AddError("Unable to upgrade resource state", err.Error())
				return
			}
			response.State.Raw = raw
		}}
	}
	return result
}

func upgradeState(ctx context.Context, data []byte, current schema.Schema, upgrade StateUpgrade) (tftypes.Value, error) {
	var values map[string]json.RawMessage
	if err := json.Unmarshal(data, &values); err != nil || values == nil {
		return tftypes.Value{}, fmt.Errorf("previous state must be a JSON object")
	}
	for old, name := range upgrade.Renames {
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
	for _, path := range upgrade.JSONDecodes {
		if err := mutateStatePath(values, path, false, func(raw json.RawMessage, exists bool) (json.RawMessage, error) {
			if !exists || string(raw) == "null" {
				return raw, nil
			}
			var decoded string
			if err := json.Unmarshal(raw, &decoded); err != nil || !json.Valid([]byte(decoded)) {
				return nil, fmt.Errorf("previous attribute %q is not valid encoded JSON", strings.Join(path, "."))
			}
			return json.RawMessage(decoded), nil
		}); err != nil {
			return tftypes.Value{}, err
		}
	}
	names := make([]string, 0, len(upgrade.Moves))
	for name := range upgrade.Moves {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, from := range names {
		var moved json.RawMessage
		if err := mutateStatePath(values, strings.Split(from, "."), false, func(raw json.RawMessage, exists bool) (json.RawMessage, error) {
			moved = raw
			return nil, nil
		}); err != nil {
			return tftypes.Value{}, err
		}
		if len(moved) == 0 || string(moved) == "null" {
			continue
		}
		to := upgrade.Moves[from]
		if err := mutateStatePath(values, strings.Split(to, "."), true, func(raw json.RawMessage, exists bool) (json.RawMessage, error) {
			if exists {
				return nil, fmt.Errorf("state upgrade would overwrite attribute %q", to)
			}
			return moved, nil
		}); err != nil {
			return tftypes.Value{}, err
		}
	}
	for _, name := range upgrade.Removals {
		delete(values, name)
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

func mutateStatePath(object map[string]json.RawMessage, path []string, create bool, mutate func(json.RawMessage, bool) (json.RawMessage, error)) error {
	if len(path) == 0 {
		return fmt.Errorf("state migration path must not be empty")
	}
	value, exists := object[path[0]]
	if len(path) == 1 {
		updated, err := mutate(value, exists)
		if err != nil {
			return err
		}
		if len(updated) == 0 {
			delete(object, path[0])
		} else {
			object[path[0]] = updated
		}
		return nil
	}
	child := map[string]json.RawMessage{}
	if exists && string(value) != "null" {
		if err := json.Unmarshal(value, &child); err != nil || child == nil {
			return fmt.Errorf("state migration path %q requires an object", strings.Join(path, "."))
		}
	} else if !create {
		return nil
	}
	if err := mutateStatePath(child, path[1:], create, mutate); err != nil {
		return err
	}
	encoded, err := json.Marshal(child)
	if err != nil {
		return err
	}
	object[path[0]] = encoded
	return nil
}
