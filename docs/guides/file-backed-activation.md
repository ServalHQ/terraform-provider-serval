---
page_title: "Enable and disable configuration - Serval"
subcategory: ""
description: |-
  Manage activation for published workflows, skills and forms.
---

# Enable and disable configuration

Activation controls whether published configuration can be used. It does not
publish or unpublish an object by itself.

| Resource | Enable | Disable |
| --- | --- | --- |
| `serval_workflow` | `disabled = false` | `disabled = true` |
| `serval_skill` (Help Desk or Catalyst) | `disabled = false` | `disabled = true` |
| `serval_form` | `is_enabled = true` | `is_enabled = false` |

Add the appropriate field to the resource's existing configuration. Omit it to
leave activation unmanaged: refresh reports the current value, and unrelated
Terraform updates do not change it. An explicit value makes Terraform restore
that value when someone changes it outside Terraform. Removing the field leaves
the current activation unchanged.

## Published content and drafts

These resources manage published content. Reads use the published configuration
and the object's current activation; an unpublished UI edit does not create
content drift. Terraform does not manage a separate draft version.

Every Terraform create or update sends and publishes the configured content,
including an update that changes only activation. For example, if Terraform
manages published content A and someone saves draft B in the UI, setting
`disabled = true` applies A again and disables the object. It can replace the
editable draft B. An empty plan makes no writes and leaves drafts alone.

Use Terraform as the source of truth for these objects' content. The provider
does not offer a draft-preserving activation-only apply mode.

## Credentials and exported configuration

Managing workflow activation requires `workflows:activate` in addition to the
normal workflow read/write/deploy permissions. Help Desk skills require
`skills:activate` alongside their read/write permissions. Catalyst skills use
`catalyst-skills:write`. Forms use the existing settings read/write permissions
and workspace authorization.

An explicitly configured activation value is sent on content updates even when
it has not changed. This includes `disabled = false` or `is_enabled = true` in
exported HCL. Give the deployment credential the corresponding permissions, or
omit the field if Terraform should not manage activation.
