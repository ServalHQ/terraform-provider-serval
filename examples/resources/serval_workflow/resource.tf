# Generated from terraform.yaml and the provider schema. DO NOT EDIT.
resource "serval_workflow" "example_workflow" {
  content      = <<EOT
import { workflow } from "serval/core";

export const main = workflow({
  fn: async () => ({ message: "Hello from Terraform" }),
});
EOT
  description  = "Return a greeting."
  disabled     = true
  name         = "Hello world"
  publish      = false
  workspace_id = "00000000-0000-4000-8000-000000000001"
}
