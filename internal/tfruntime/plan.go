package tfruntime

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// ModifyPlan retains refreshed state only when every difference is an unknown,
// unconfigured computed attribute. Framework can mark unrelated computed values
// unknown after a formerly configured optional-computed collection is omitted.
// Any known change, configured unknown, structural difference, or unresolved
// schema path leaves the plan untouched.
func (r *managedResource[M]) ModifyPlan(ctx context.Context, request resource.ModifyPlanRequest, response *resource.ModifyPlanResponse) {
	if !r.definition.PreserveNoopComputed || len(response.RequiresReplace) > 0 || request.Plan.Raw.IsNull() || request.State.Raw.IsNull() || !request.Config.Raw.IsFullyKnown() {
		return
	}
	differences, err := request.State.Raw.Diff(request.Plan.Raw)
	if err != nil || len(differences) == 0 {
		return
	}
	schema := r.currentSchema(ctx)
	var computedParents []*tftypes.AttributePath
	for _, difference := range differences {
		// Diff also reports descendants as absent beneath an unknown object or
		// collection. Its accepted parent already accounts for those values.
		covered := false
		for _, parent := range computedParents {
			steps, prefix := difference.Path.Steps(), parent.Steps()
			if len(steps) >= len(prefix) && tftypes.NewAttributePathWithSteps(steps[:len(prefix)]).Equal(parent) {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		if difference.Value1 == nil || !difference.Value1.IsFullyKnown() || difference.Value2 == nil || difference.Value2.IsKnown() {
			return
		}
		attribute, err := schema.AttributeAtTerraformPath(ctx, difference.Path)
		if err != nil || !attribute.IsComputed() || !nullConfigurationAt(request.Config.Raw, difference.Path) {
			return
		}
		computedParents = append(computedParents, difference.Path)
	}
	response.Plan.Raw = request.State.Raw.Copy()
}

func nullConfigurationAt(value tftypes.Value, path *tftypes.AttributePath) bool {
	for _, step := range path.Steps() {
		if value.IsNull() {
			return true
		}
		if !value.IsKnown() {
			return false
		}
		child, err := value.ApplyTerraform5AttributePathStep(step)
		if err != nil {
			return false
		}
		var ok bool
		value, ok = child.(tftypes.Value)
		if !ok {
			return false
		}
	}
	return value.IsNull()
}
