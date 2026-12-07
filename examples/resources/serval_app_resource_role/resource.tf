# Generated from terraform.yaml and the provider schema. DO NOT EDIT.
resource "serval_app_resource_role" "example_app_resource_role" {
  name = "Project administrator"
  provisioning_method = {
    linked_roles = {
      linked_role_ids = ["00000000-0000-4000-8000-000000000002"]
    }
  }
  resource_id = "00000000-0000-4000-8000-000000000001"
}
