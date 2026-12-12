# Generated from terraform.yaml and the provider schema. DO NOT EDIT.
resource "serval_sla_definition" "example_sla_definition" {
  name                    = "Four hour resolution"
  target_duration_seconds = 14400
  use_calendar_time       = true
  workspace_id            = "00000000-0000-4000-8000-000000000001"
}
