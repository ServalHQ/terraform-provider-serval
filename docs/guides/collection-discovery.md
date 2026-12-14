---
page_title: "Discover workspace configuration - Serval"
subcategory: ""
description: |-
  Discover skills, forms, access profiles, grants and named approval procedures.
---

# Discover workspace configuration

Collection data sources return `items` in stable ID order. They read existing
objects without adopting them into Terraform, publishing drafts or exporting
configuration. Every source in this guide requires `workspace_id`.

## Help-desk and Catalyst skills

List each skill kind explicitly when both are needed:

```hcl
data "serval_skills" "help_desk" {
  workspace_id = var.workspace_id
  skill_type   = "SKILL_TYPE_HELP_DESK"
}

data "serval_skills" "catalyst" {
  workspace_id = var.workspace_id
  skill_type   = "SKILL_TYPE_CATALYST"
}
```

Omitting `skill_type` or setting `SKILL_TYPE_UNSPECIFIED` lists help-desk skills.
Catalyst reads require
`catalyst-skills:read` on a shared workspace; help-desk reads require
`skills:read`. API keys cannot access personal workspaces.

Skills and forms collections omit source `content` and folder placement. Their
names and descriptions come from the List API and can describe saved drafts.
For published configuration, resolve the intended item ID and read the singular
`serval_skill` or `serval_form` data source. A list does not automatically GET each
item or combine multiple matches into one object.

## Forms, profiles and grants

```hcl
data "serval_forms" "drafts" {
  workspace_id = var.workspace_id
  is_published = false
}

data "serval_access_profiles" "all" {
  workspace_id = var.workspace_id
}

data "serval_access_profile_grants" "profile" {
  workspace_id      = var.workspace_id
  access_profile_id = var.access_profile_id
}
```

`is_published = false` selects never-published forms; omission returns both
published and never-published forms. Profiles optionally filter by `workflow_id`.
Profile list output uses `current_workspace` and `workspace_roles` in both direct
and birthright matching criteria, matching the singular source and managed
resource.

Grants optionally filter by `access_profile_id` and at most one resource filter:
`workflow_id`, `app_resource_role_id`, `form_id`, `knowledge_item_id` or `skill_id`.
PAPI validates filter combinations and referenced objects. Profile lists exclude
the deprecated, unbounded inline grant summary; use `serval_access_profile_grants`
instead. Reads require `settings:read`.

## Named approval procedures

```hcl
data "serval_approval_procedures" "named" {
  workspace_id = var.workspace_id
}
```

This source uses the workspace's named approval-procedure API. It does not revive
the legacy policy-bound or workflow-bound approval resources. The API returns one
complete collection; the provider makes no cursor requests for it. Approval step
output has the same single fallback level as `serval_approval_procedure`.

The other four collections read every API page. Empty collections return `[]`.
Authorization failures, invalid responses, duplicate identities and pagination
failures return an error rather than partial state. Adding these data sources
does not change automatic-export coverage.
