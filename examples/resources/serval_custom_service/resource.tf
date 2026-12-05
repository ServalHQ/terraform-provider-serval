resource "serval_custom_service" "example_custom_service" {
  name         = "Internal service"
  workspace_id = "workspace-id"
  domain       = "internal.example.com"
}
