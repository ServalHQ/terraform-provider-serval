// File generated from our OpenAPI spec by Stainless. See CONTRIBUTING.md for details.

package skill_test

import (
	"context"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/services/skill"
	"github.com/ServalHQ/terraform-provider-serval/internal/test_helpers"
)

func TestSkillModelSchemaParity(t *testing.T) {
	t.Parallel()
	model := (*skill.SkillModel)(nil)
	schema := skill.ResourceSchema(context.TODO())
	errs := test_helpers.ValidateResourceModelSchemaIntegrity(model, schema)
	errs.Report(t)
}
