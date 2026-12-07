# Generated from terraform.yaml and the provider schema. DO NOT EDIT.
resource "serval_approval_procedure" "example_approval_procedure" {
  name = "Engineering approval"
  steps = [{
    approvers = [{
      notify = true
      user = {
        user_id = "00000000-0000-4000-8000-000000000002"
      }
    }]
    rule = "APPROVAL_PROCEDURE_STEP_RULE_ANY"
  }]
  workspace_id = "00000000-0000-4000-8000-000000000001"
}
