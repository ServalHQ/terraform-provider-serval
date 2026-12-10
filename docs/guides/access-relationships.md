---
page_title: "Access relationships - Serval"
subcategory: ""
description: |-
  Manage individual owner assignments without replacing the complete owner list.
---

# Manage individual owners

An access relationship assigns a user or group as an owner of an app instance,
resource, role, workspace, or knowledge item. It does not grant access to the
underlying app or provision a role. The public API currently supports the
`ACCESS_RELATIONSHIP_TYPE_OWNER` relationship type.

`serval_access_relationship` manages one assignment. Updating its target keeps
the relationship ID; changing the subject replaces the assignment. Destroying
it removes only that assignment, leaving the subject and its other owners in
place. The target user or group must already exist.

```hcl
data "serval_app_resource" "synced_group" {
  app_instance_id = var.okta_app_instance_id
  external_id     = var.okta_group_id
}

resource "serval_access_relationship" "owner" {
  subject_type      = "ACCESS_RELATIONSHIP_SUBJECT_TYPE_RESOURCE"
  subject_id        = data.serval_app_resource.synced_group.id
  relationship_type = "ACCESS_RELATIONSHIP_TYPE_OWNER"
  target_type       = "ACCESS_RELATIONSHIP_TARGET_TYPE_GROUP"
  target_id         = var.serval_owner_group_id
}
```

This configuration looks up the synced object and manages its owner assignment
separately. It does not manage the synced object's name, membership, or lifecycle.
The provider uses the same owner APIs as the application; any integration that
also writes these assignments remains a competing writer.

Do not configure a subject's full `owners` field and individual relationship
resources for that same subject. The full field replaces the entire owner set
and can remove separately managed assignments. If Terraform also manages the
subject, leave its `owners` field omitted. An explicit empty owner set is a
request to remove owners, not an opt-out.

| Subject | `subject_type` |
| --- | --- |
| App instance | `ACCESS_RELATIONSHIP_SUBJECT_TYPE_APP_INSTANCE` |
| App resource | `ACCESS_RELATIONSHIP_SUBJECT_TYPE_RESOURCE` |
| App resource role | `ACCESS_RELATIONSHIP_SUBJECT_TYPE_ENTITLEMENT` |
| Workspace | `ACCESS_RELATIONSHIP_SUBJECT_TYPE_TEAM` |
| Knowledge item | `ACCESS_RELATIONSHIP_SUBJECT_TYPE_KNOWLEDGE_ITEM` |

Use `ACCESS_RELATIONSHIP_TARGET_TYPE_USER` or
`ACCESS_RELATIONSHIP_TARGET_TYPE_GROUP` for the target. The machine credential
must be allowed to view and update the subject.

## Look up and import assignments

The plural data source requires a subject type and ID. It reads every page and
returns `items` sorted by relationship ID. Optional `target_id`, `target_type`,
and `relationship_type` fields filter the results at the API.

```hcl
data "serval_access_relationships" "owners" {
  subject_type = "ACCESS_RELATIONSHIP_SUBJECT_TYPE_APP_INSTANCE"
  subject_id   = var.app_instance_id
}

data "serval_access_relationship" "existing" {
  id = var.relationship_id
}

import {
  to = serval_access_relationship.owner
  id = var.relationship_id
}
```

Import uses the relationship's own UUID, not the subject or target ID. Import an
existing assignment instead of creating the same subject/type/target tuple
again; the API rejects duplicate assignments. Removing a required tuple field
from configuration is not a clear operation: destroy the relationship to remove
the owner.

Export of independent owner relationships is explicitly disabled in this
catalog. Exporting a parent with its full `owners` field alongside individual
links would make the two configurations compete. Export requests containing
`serval_access_relationship` fail without partial output. Resource CRUD, both
data sources and UUID import remain available; backend export discovery is a
separate capability.
