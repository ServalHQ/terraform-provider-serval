# Generated from terraform.yaml and the provider schema. DO NOT EDIT.
resource "serval_access_relationship" "example_access_relationship" {
  relationship_type = "ACCESS_RELATIONSHIP_TYPE_OWNER"
  subject_id        = "00000000-0000-4000-8000-000000000001"
  subject_type      = "ACCESS_RELATIONSHIP_SUBJECT_TYPE_APP_INSTANCE"
  target_id         = "00000000-0000-4000-8000-000000000002"
  target_type       = "ACCESS_RELATIONSHIP_TARGET_TYPE_USER"
}
