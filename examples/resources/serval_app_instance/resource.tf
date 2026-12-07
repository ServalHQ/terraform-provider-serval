# Generated from terraform.yaml and the provider schema. DO NOT EDIT.
resource "serval_app_instance" "example_app_instance" {
  external_service_instance_id = "example-organization"
  name                         = "Engineering GitHub"
  service                      = "github"
  workspace_id                 = "00000000-0000-4000-8000-000000000001"
}
