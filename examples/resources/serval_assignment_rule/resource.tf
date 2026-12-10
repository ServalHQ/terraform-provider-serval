# Generated from terraform.yaml and the provider schema. DO NOT EDIT.
resource "serval_assignment_rule" "example_assignment_rule" {
  actions = [{
    assigned_entity_id   = "00000000-0000-4000-8000-000000000002"
    assigned_entity_type = "ASSIGNED_ENTITY_TYPE_USER"
  }]
  conditions = [{
    conditions = [{
      ticket_priority = {
        operator   = "RULE_CONDITION_OPERATOR_IN"
        priorities = ["urgent"]
      }
    }]
  }]
  workspace_id = "00000000-0000-4000-8000-000000000001"
}
