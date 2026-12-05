// File generated from our OpenAPI spec by Stainless. See CONTRIBUTING.md for details.

package skill_test

import (
	"context"
	"testing"

	"github.com/ServalHQ/terraform-provider-serval/internal/services/skill"
	"github.com/ServalHQ/terraform-provider-serval/internal/test_helpers"
)

func TestSkillDataSourceModelSchemaParity(t *testing.T) {
	t.Parallel()
	model := (*skill.SkillDataSourceModel)(nil)
	schema := skill.DataSourceSchema(context.TODO())
	errs := test_helpers.ValidateDataSourceModelSchemaIntegrity(model, schema)
	errs.Report(t)
}
