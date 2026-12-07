# Generated from terraform.yaml and the provider schema. DO NOT EDIT.
resource "serval_access_profile" "example_access_profile" {
  matching_criteria = {
    groups = {
      excluded_group_ids = []
      included_group_ids = ["00000000-0000-4000-8000-000000000002"]
      match_type         = "ACCESS_PROFILE_GROUP_MATCH_TYPE_ANY"
    }
  }
  name         = "Engineering access"
  workspace_id = "00000000-0000-4000-8000-000000000001"
}
