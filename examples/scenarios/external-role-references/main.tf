terraform {
  required_version = ">= 1.13.5"
  required_providers {
    okta = {
      source = "okta/okta"
    }
    serval = {
      source = "servalhq/serval"
    }
  }
}

provider "okta" {}
provider "serval" {}

variable "workspace_id" {
  type = string
}

variable "serval_okta_connection_id" {
  type        = string
  description = "Existing authorized Serval connection to the same Okta organization."
}

variable "approver_user_id" {
  type        = string
  description = "Canonical Serval ID of the approval user."
}

variable "requester_workspace_roles" {
  type        = set(string)
  description = "Workspace roles allowed to request access, such as TEAM_ROLE_VIEWER. An empty set includes every workspace member."
}

variable "application_name" {
  type    = string
  default = "Engineering application"
}

variable "application_service" {
  type        = string
  description = "Serval service identifier for the catalog application, such as github."
}

variable "service_instance_id" {
  type        = string
  description = "The catalog service's instance key, such as a GitHub organization; not the Okta app ID."
}

variable "redirect_uri" {
  type        = string
  description = "OIDC callback URL of the application being configured."
}

resource "okta_app_oauth" "application" {
  label          = var.application_name
  type           = "web"
  grant_types    = ["authorization_code"]
  response_types = ["code"]
  redirect_uris  = [var.redirect_uri]
}

resource "okta_group" "application_users" {
  name        = "${var.application_name} users"
  description = "Users granted application access through Serval"
}

resource "okta_app_group_assignment" "application_users" {
  app_id   = okta_app_oauth.application.id
  group_id = okta_group.application_users.id
}

resource "serval_approval_procedure" "application" {
  workspace_id = var.workspace_id
  name         = "${var.application_name} approval"
  steps = [{
    rule                = "APPROVAL_PROCEDURE_STEP_RULE_ANY"
    allow_self_approval = true
    auto_approve_self   = true
    approvers = [{
      notify = true
      user   = { user_id = var.approver_user_id }
    }]
  }]
}

resource "serval_access_policy" "application" {
  workspace_id                   = var.workspace_id
  name                           = "${var.application_name} access"
  approval_procedure_id          = serval_approval_procedure.application.id
  require_business_justification = true
  max_access_minutes             = 0
}

resource "serval_app_instance" "application" {
  workspace_id                 = var.workspace_id
  name                         = var.application_name
  service                      = var.application_service
  external_service_instance_id = var.service_instance_id
  access_requests_enabled      = true
  default_access_policy_id     = serval_access_policy.application.id
}

data "serval_app_resources" "application" {
  app_instance_id = serval_app_instance.application.id
}

resource "serval_app_resource_role" "application_user" {
  resource_id = one([
    for item in data.serval_app_resources.application.items : item.id
    if item.resource_type == "access"
  ])
  name             = "User"
  access_policy_id = serval_access_policy.application.id
  requests_enabled = true
  provisioning_method = {
    linked_roles = {
      external_roles = {
        roles = [{
          source_app_instance_id = var.serval_okta_connection_id
          external_app_id        = okta_app_oauth.application.id
          resource_type          = "group"
          external_id            = okta_group.application_users.id
          role_name              = "Member"
        }]
      }
    }
  }
  depends_on = [okta_app_group_assignment.application_users]
}

resource "serval_access_profile" "application_requesters" {
  workspace_id = var.workspace_id
  name         = "${var.application_name} requesters"
  matching_criteria = {
    current_workspace = {
      workspace_roles = var.requester_workspace_roles
    }
  }
}

resource "serval_access_profile_grant" "application_requesters" {
  access_profile_id    = serval_access_profile.application_requesters.id
  app_resource_role_id = serval_app_resource_role.application_user.id
}

output "application_role_id" {
  value = serval_app_resource_role.application_user.id
}

output "source_member_role_ids" {
  value = [
    for reference in serval_app_resource_role.application_user.provisioning_method.linked_roles.external_roles.roles : reference.resolved_role_id
  ]
}
