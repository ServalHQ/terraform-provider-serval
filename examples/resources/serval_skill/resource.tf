# Generated from terraform.yaml and the provider schema. DO NOT EDIT.
resource "serval_skill" "example_skill" {
  content      = <<EOT
Ask which operating system and VPN client the requester uses.
Confirm their internet connection works, then guide them through
restarting the VPN client. Escalate persistent errors to the help desk.
EOT
  description  = "Use when someone cannot connect to the company VPN."
  disabled     = true
  name         = "Troubleshoot a VPN connection"
  publish      = false
  skill_type   = "SKILL_TYPE_HELP_DESK"
  workspace_id = "00000000-0000-4000-8000-000000000001"
}
