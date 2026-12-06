resource "serval_group" "example_group" {
  name     = "Organization group"
  user_ids = []
}

resource "serval_group" "workspace_group" {
  name                 = "Workspace group"
  manager_workspace_id = var.workspace_id
  user_ids             = []
}
