# Assignment rules

`serval_assignment_rule` manages one workspace routing rule's conditions and
assignment actions. Creation appends after existing rules. Content updates keep
its identity and precedence; deletion removes only that rule. Changing
`workspace_id` replaces the rule.

`display_order` is computed. Lower values run first, and the first matching rule
wins. Values can have gaps after deletion. Terraform does not reorder rules or
manage the workspace's fallback assignment. Use the workspace routing settings
to control those separately. Creating a rule does not preempt earlier matches.

Declare `conditions` explicitly. Groups are ORed, with AND inside each group;
each condition selects exactly one typed variant. `conditions = []` clears the
conditions and makes the rule match every ticket. This can prevent later rules
from matching. Every referenced schedule, category or other object must already
exist; the API owns validation and authorization.

Actions assign either one or more workspace users, or one group. A group must
already be a workspace assignment group; ordinary group membership alone does
not enable it for routing. At least one action is required. Rules that the typed
API cannot represent must be edited in the application before adopting them.

The [resource example](../examples/resources/serval_assignment_rule/resource.tf)
uses a priority condition and a user action. Replace its placeholder IDs with
existing workspace and user IDs. Machine credentials need permission to view,
update and delete assignment rules in that workspace.

Import an existing rule with both workspace and rule ID:

```sh
terraform import serval_assignment_rule.example 'WORKSPACE_ID/RULE_ID'
```

URL-encode each segment separately if either value contains `/`. The `id` state
attribute remains the rule's canonical ID. The workspace is retained through
refresh and failed create read-back so recovery does not lose its scope.

`serval_assignment_rule` also has a known-ID data source requiring `workspace_id`
and `id`. `serval_assignment_rules` reads all rules in a workspace into `items`.
The shared list runtime sorts by ID; use each item's `display_order` to interpret
precedence. Neither source adopts or modifies the rules. Fallback assignments
are not included in the list source.

Automatic export is deferred: rule read responses do not contain their workspace,
so the exporter cannot reconstruct the required scope from the response alone.
Scoped manual import and both data sources are supported independently.
