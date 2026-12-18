# Changelog

## 1.2.0 (2026-12-18)

### Features

- Enable or disable workflows and both Help Desk and Catalyst skills with `disabled`, and forms with `is_enabled`.
- Read live activation during refresh, data-source reads and import. Omit the setting to leave activation unmanaged; configure it explicitly to correct activation drift.
- Expose additional computed API attributes, including app-instance connection slugs, group sync sources and user status.

### Usage

These resources continue to manage published content. Every create or update publishes the configured content, including activation-only updates; it can replace a newer editable UI draft. Separate draft management is not included. See the [activation guide](https://registry.terraform.io/providers/ServalHQ/serval/1.2.0/docs/guides/file-backed-activation).

Workflow activation requires `workflows:activate`; Help Desk skill activation requires `skills:activate`, alongside the existing read/write and publication permissions. Catalyst skills use `catalyst-skills:write`; forms use existing settings permissions. Explicit activation values require these permissions on subsequent content updates as well.

Update the provider version constraint if necessary and run `terraform init -upgrade` to install this release.

## 1.1.0 (2026-12-14)

This release adds on-demand external role resolution, independent owner assignments, and more collection data sources. The provider now exposes 14 managed resources and 32 data sources.

### Features

- Link a managed app resource role to a newly created native Okta group through `provisioning_method.linked_roles.external_roles`. Create and update synchronously resolve the group's builtin Member role without waiting for scheduled ingestion. External selectors and computed resolved IDs persist in Terraform state; plan, refresh and import remain read-only.
- Manage individual owner assignments with `serval_access_relationship`, and discover assignments with the corresponding singular and plural data sources. Updating or removing one relationship preserves unrelated owners.
- Discover skills, forms, access profiles, access-profile grants and named approval procedures with `serval_skills`, `serval_forms`, `serval_access_profiles`, `serval_access_profile_grants` and `serval_approval_procedures`.
- Add shared support for scoped import identities and APIs that return a complete collection in one response.

### Configuration changes

- The `owners` attributes on `serval_app_instance`, `serval_app_resource` and `serval_app_resource_role` are now read-only snapshots. Remove inline owner configuration and manage each owner assignment with `serval_access_relationship`. Import existing relationships before applying when adopting them into Terraform. This is a configuration-breaking change from 1.0.0.

### External role requirements and limits

- External role resolution requires a compatible backend deployment, an existing authorized Okta connection in the same Serval workspace, and native `OKTA_GROUP` objects with builtin Member provisioning. Manual or custom-workflow Member provisioning is not supported by this operation.
- Scoped API credentials need `apps:sync` and `apps:write`, plus `apps:read` for normal reads. The complete approval/policy/requester example also needs `settings:read` and `settings:write`.
- Upstream objects must exist when the role write runs. Reference the Okta group's Terraform ID to establish that dependency. Configure the Okta application and group assignment separately when they are needed for application access.
- Resolution accepts at most ten external references and has a 50-second backend deadline, including worker startup. Mutation requests are not automatically retried; a timeout may require another apply.
- Targeted import does not enable background synchronization. Keep normal resource sync enabled for ongoing upstream changes and deletions. Deleting the managed Serval role preserves source inventory and upstream Okta objects.

## 1.0.0 (2026-12-11)

The first stable release of the successor Serval Terraform provider uses typed public APIs and a generated resource catalog. This is a breaking major release from v0.26.0.

### Features

- Manage 13 resource types, with 16 singular data sources and nine paginated list data sources. See the [catalog coverage](https://github.com/ServalHQ/terraform-provider-serval/blob/v1.0.0/docs/catalog-coverage.md).
- Manage workspace-owned groups, named approval procedures, independent access-profile grants, and both help-desk and Catalyst skills.
- Workflow, form and skill writes publish their configuration; reads use the published view.
- Resolve app resources by app instance and external ID, and roles by resource and name. Optional bounded waiting supports objects that become available after upstream synchronization; lookups do not adopt or modify synced objects.
- Preserve supported existing resource identities through declared state upgrades, with generated examples and reference documentation.

### Fixes since 1.0.0-rc.1

- Preserve workspace conditions when copying access-profile data-source criteria into managed profiles, including birthright criteria.
- Add scoped selectors to the existing app-resource and app-resource-role data sources, while retaining canonical-ID reads.

### Breaking changes and migration

- Review the [migration guide](https://github.com/ServalHQ/terraform-provider-serval/blob/v1.0.0/docs/successor-lifecycle.md) before upgrading from v0.26.0. Back up state, update HCL and inspect the plan before applying. State upgrades do not rewrite HCL or automatically move resources between type names.
- Replace `serval_team` with `serval_workspace` and `serval_guidance` with `serval_skill`. Parent-bound approval-procedure resources are replaced by named procedures and explicit references; preserve existing approval gates during migration.
- Managed `serval_user`, `serval_team_user`, `serval_tag` and `serval_approval_delegation` types have no replacement in this release. Decide how existing objects will be managed before upgrading.
- Remove `prefetch_for_teams`, `prefetch_cache_path` and legacy `find_one_by` configuration. Review workspace field names, nested provisioning shapes, defaults and approval references.
- For rc.1 configurations, update access-profile data-source traversals from `current_team.team_roles` to `current_workspace.workspace_roles`, and from `current_team.custom_roles` to `current_workspace.custom_roles`, under both criteria paths. Refresh the data source and review the plan.

### Compatibility

Required backend API behavior and permission scopes are documented in the catalog and migration guide. Publishing this provider does not update the provider version selected by `serval tf pull`.

## 0.26.0 (2026-03-26)

Full Changelog: [v0.25.0...v0.26.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.25.0...v0.26.0)

### Features

* **api:** manual updates ([f249b54](https://github.com/ServalHQ/terraform-provider-serval/commit/f249b5406676458f3dcd95c65d708936a454b481))


### Chores

* **internal:** codegen related update ([30888e8](https://github.com/ServalHQ/terraform-provider-serval/commit/30888e8e87b4389be46c77e459d3a70548142f55))

## 0.25.0 (2026-03-26)

Full Changelog: [v0.24.1...v0.25.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.24.1...v0.25.0)

### Features

* Add cache fast path to skip API lookups when item already cached ([#49](https://github.com/ServalHQ/terraform-provider-serval/issues/49)) ([9fb98b6](https://github.com/ServalHQ/terraform-provider-serval/commit/9fb98b60a5acb402799c794c820038604f1eacf3))
* add resource caching to improve plan/apply performance ([#40](https://github.com/ServalHQ/terraform-provider-serval/issues/40)) ([6d342e2](https://github.com/ServalHQ/terraform-provider-serval/commit/6d342e206cc77cf689b1cc10fdeee309221b130f))
* **api:** update via SDK Studio ([788de9f](https://github.com/ServalHQ/terraform-provider-serval/commit/788de9ffe8183fd335c1799b46221de7f7b8a849))
* **api:** update via SDK Studio ([a0f2c63](https://github.com/ServalHQ/terraform-provider-serval/commit/a0f2c63ff498cf4abf77a2e83c3180f6641b72d8))
* **api:** update via SDK Studio ([2b6a003](https://github.com/ServalHQ/terraform-provider-serval/commit/2b6a00368d8e8f455d5f0615090be17f177ef1d2))
* **api:** update via SDK Studio ([57337d0](https://github.com/ServalHQ/terraform-provider-serval/commit/57337d05e80108b2edd2602837ffef49557677ae))
* **api:** update via SDK Studio ([652e9cd](https://github.com/ServalHQ/terraform-provider-serval/commit/652e9cd4aa679af8983cd220ab75b2d8dc7caaf4))
* **api:** update via SDK Studio ([7384a4d](https://github.com/ServalHQ/terraform-provider-serval/commit/7384a4d3949e1bcfa1fc819b830923738a9f46a1))
* **api:** update via SDK Studio ([84de47b](https://github.com/ServalHQ/terraform-provider-serval/commit/84de47be0e1c094d9950702ce6dd8c6625cf4fd8))
* **api:** update via SDK Studio ([e4faf09](https://github.com/ServalHQ/terraform-provider-serval/commit/e4faf091a790faeffec72bb01d2e367c0f97350c))
* **api:** update via SDK Studio ([88e9938](https://github.com/ServalHQ/terraform-provider-serval/commit/88e9938ca57bb648a41e07b10b344bfe9f02b015))
* **api:** update via SDK Studio ([2e4a46b](https://github.com/ServalHQ/terraform-provider-serval/commit/2e4a46b0283298bf5b303d238aa9bfde2a7f8426))
* **api:** update via SDK Studio ([2cbff8b](https://github.com/ServalHQ/terraform-provider-serval/commit/2cbff8b58f0c142c39570ace1be6c3eb0d54025e))
* **api:** update via SDK Studio ([f6e83de](https://github.com/ServalHQ/terraform-provider-serval/commit/f6e83de950972998c5779956c04e1b379c6e356b))
* **api:** update via SDK Studio ([b4981a5](https://github.com/ServalHQ/terraform-provider-serval/commit/b4981a58654362f50e9986b6489c891d7022c27d))
* **api:** update via SDK Studio ([d32b7ad](https://github.com/ServalHQ/terraform-provider-serval/commit/d32b7ad112e64a85a366de31a66bd7c04734fa66))
* **api:** update via SDK Studio ([d016b36](https://github.com/ServalHQ/terraform-provider-serval/commit/d016b36f8e4bf7ee3536ae2dd16956bb60a69b1f))
* **api:** update via SDK Studio ([eb189f1](https://github.com/ServalHQ/terraform-provider-serval/commit/eb189f159e75248c8fab82aae78cb40bcb5a09c2))
* **api:** update via SDK Studio ([8c98a75](https://github.com/ServalHQ/terraform-provider-serval/commit/8c98a75233faa73f663e05dab82a449f0545d528))
* **api:** update via SDK Studio ([8e06891](https://github.com/ServalHQ/terraform-provider-serval/commit/8e0689136542df4e26bd9882e7429a1dc833b7f9))
* **api:** update via SDK Studio ([ccff8b3](https://github.com/ServalHQ/terraform-provider-serval/commit/ccff8b3a93c1bde606a0c8e48549fc45646bdcbf))
* **api:** update via SDK Studio ([74e464d](https://github.com/ServalHQ/terraform-provider-serval/commit/74e464d484dd45c53ca78df3d861c41f2cd93820))
* **api:** update via SDK Studio ([70d62dd](https://github.com/ServalHQ/terraform-provider-serval/commit/70d62ddc3a1226f338f772555ed82e4f01f78c91))
* **api:** update via SDK Studio ([9344709](https://github.com/ServalHQ/terraform-provider-serval/commit/9344709aef02f556b0f466e17c928da29f432b98))
* **api:** update via SDK Studio ([a8783ab](https://github.com/ServalHQ/terraform-provider-serval/commit/a8783ab5eac8ef3b628f397a31fb1070d0ff8294))
* **api:** update via SDK Studio ([15a1f90](https://github.com/ServalHQ/terraform-provider-serval/commit/15a1f900da879475e756b3d460928744aa707314))
* **api:** update via SDK Studio ([f7540a5](https://github.com/ServalHQ/terraform-provider-serval/commit/f7540a56566901af514ea86f79836d8aba73e56a))
* **api:** update via SDK Studio ([b256c16](https://github.com/ServalHQ/terraform-provider-serval/commit/b256c165aaad8ecbf103918facdeb6a24b530add))
* **api:** update via SDK Studio ([e0b0b87](https://github.com/ServalHQ/terraform-provider-serval/commit/e0b0b879d6309476aaf89354ccafe71c1257c61c))
* **api:** update via SDK Studio ([4c9125f](https://github.com/ServalHQ/terraform-provider-serval/commit/4c9125f18f3620f3b0f5b7767bd0263f1a120925))
* **api:** update via SDK Studio ([8895fe1](https://github.com/ServalHQ/terraform-provider-serval/commit/8895fe1083e4a729b884494a7378aaa8654182a0))
* **api:** update via SDK Studio ([fcbaa13](https://github.com/ServalHQ/terraform-provider-serval/commit/fcbaa134989171b4a131200a7223064e3b3b6c48))
* **api:** update via SDK Studio ([a13141e](https://github.com/ServalHQ/terraform-provider-serval/commit/a13141e85564478968402dbe48e3aa62dca8dcc1))
* **api:** update via SDK Studio ([e0777d8](https://github.com/ServalHQ/terraform-provider-serval/commit/e0777d8e2cb1eafbf61ca538a2bbb01c097c839e))
* **api:** update via SDK Studio ([4b258c0](https://github.com/ServalHQ/terraform-provider-serval/commit/4b258c0eac00d367d80b66c299c429d644963a0b))
* **api:** update via SDK Studio ([adee1f5](https://github.com/ServalHQ/terraform-provider-serval/commit/adee1f5087c150b4eebeeeac21bca5d6f52d95b6))
* **api:** update via SDK Studio ([3e0ae35](https://github.com/ServalHQ/terraform-provider-serval/commit/3e0ae35ffb616e904b5926eabf873cf28b78a411))
* **api:** update via SDK Studio ([25d8227](https://github.com/ServalHQ/terraform-provider-serval/commit/25d8227d2475f6e57ff52e0d6210cab030c68874))
* **api:** update via SDK Studio ([c1c07c0](https://github.com/ServalHQ/terraform-provider-serval/commit/c1c07c0940beccafac2793d8ed0739a644571adb))
* **api:** update via SDK Studio ([f3a3947](https://github.com/ServalHQ/terraform-provider-serval/commit/f3a39475758febb97a991e381b8f7a76161055d8))
* **api:** update via SDK Studio ([57ff5ba](https://github.com/ServalHQ/terraform-provider-serval/commit/57ff5ba0e7d41da3276e36b0902d616b7d5e0ee4))
* **api:** update via SDK Studio ([879aae7](https://github.com/ServalHQ/terraform-provider-serval/commit/879aae704e5872b6b7e68cf1d82e4f2d24f784d2))
* direct state and HCL generation bypassing OpenTofu import ([#65](https://github.com/ServalHQ/terraform-provider-serval/issues/65)) ([f6b98d4](https://github.com/ServalHQ/terraform-provider-serval/commit/f6b98d41523fda63b45a6603d3c3aadcbe0f61c4))
* eliminate two-phase prefetch using team-scoped approval procedure endpoints ([#64](https://github.com/ServalHQ/terraform-provider-serval/issues/64)) ([a11d9ed](https://github.com/ServalHQ/terraform-provider-serval/commit/a11d9ed53dfd813ab31cf0cd74d2af213df44201))
* **team:** add name and prefix-based lookup for team data source ([#17](https://github.com/ServalHQ/terraform-provider-serval/issues/17)) ([d5bb5f5](https://github.com/ServalHQ/terraform-provider-serval/commit/d5bb5f51b76da751a439df15c7a619f93404c5ed))
* **user:** add email-based lookup for user data source ([#19](https://github.com/ServalHQ/terraform-provider-serval/issues/19)) ([940ccd4](https://github.com/ServalHQ/terraform-provider-serval/commit/940ccd4e3fcb25fdac9841d34fc9a547f8d6b36b))


### Bug Fixes

* Disable response body logging and upgrade to serval-go v0.10.0 ([#47](https://github.com/ServalHQ/terraform-provider-serval/issues/47)) ([afe02ec](https://github.com/ServalHQ/terraform-provider-serval/commit/afe02ec9896a985bc4ceb8709631d3dfe6b2c9bf))
* eliminate spurious diffs on serval_group resources ([#70](https://github.com/ServalHQ/terraform-provider-serval/issues/70)) ([9dfbb40](https://github.com/ServalHQ/terraform-provider-serval/commit/9dfbb4080cd56946f60c2e14b2d387a1ebf20343))
* make ApprovalStep.id optional to fix OpenTofu import config generation ([#57](https://github.com/ServalHQ/terraform-provider-serval/issues/57)) ([fc6cdad](https://github.com/ServalHQ/terraform-provider-serval/commit/fc6cdaddafde3b69e35b4ddeb1440c7e5fd83c16))
* make ApprovalStep.id optional to fix OpenTofu import config generation ([#59](https://github.com/ServalHQ/terraform-provider-serval/issues/59)) ([24edc0c](https://github.com/ServalHQ/terraform-provider-serval/commit/24edc0c820e79d2c90f46514a1a03c6ce4f1d95b))
* prevent thundering herd in import cache ([#44](https://github.com/ServalHQ/terraform-provider-serval/issues/44)) ([cce880b](https://github.com/ServalHQ/terraform-provider-serval/commit/cce880b4f2d06433b280853e0a11b098e2af70c0))
* properly handle null nested objects in customfield marshaling ([25aa57e](https://github.com/ServalHQ/terraform-provider-serval/commit/25aa57ee199fc0c815b5d6097e06abee6414658d))
* run go mod tidy to fix missing go.sum entries ([#27](https://github.com/ServalHQ/terraform-provider-serval/issues/27)) ([daf1b41](https://github.com/ServalHQ/terraform-provider-serval/commit/daf1b413e7a3403fa14e8a689a1bfd0756d694fa))
* use HCL library's own string escaping to prevent parse failures ([#68](https://github.com/ServalHQ/terraform-provider-serval/issues/68)) ([4a563b5](https://github.com/ServalHQ/terraform-provider-serval/commit/4a563b5d07a05850316420d2bdb5913d855b6f18))
* use Unmarshal instead of UnmarshalComputed in cache loading ([#52](https://github.com/ServalHQ/terraform-provider-serval/issues/52)) ([754aefd](https://github.com/ServalHQ/terraform-provider-serval/commit/754aefd563979966e8067ef4158013937467c4f9))
* use write count instead of loop index for list-of-objects comma separator ([#72](https://github.com/ServalHQ/terraform-provider-serval/issues/72)) ([00dadfc](https://github.com/ServalHQ/terraform-provider-serval/commit/00dadfcde9ae5db6617d9f7f64a74f067dd76d30))


### Reverts

* remove ApprovalStep.id optional workaround ([#60](https://github.com/ServalHQ/terraform-provider-serval/issues/60)) ([86d38a8](https://github.com/ServalHQ/terraform-provider-serval/commit/86d38a8eb216468186ae2ad7e958585bf9e4ee5b))


### Chores

* bump serval-go from v0.7.1 to v0.8.0 ([#33](https://github.com/ServalHQ/terraform-provider-serval/issues/33)) ([4ac4b1a](https://github.com/ServalHQ/terraform-provider-serval/commit/4ac4b1adeb0769cc9e69a409d54b12fff937090b))
* configure new SDK language ([0076001](https://github.com/ServalHQ/terraform-provider-serval/commit/0076001b4e89938bb5a45bb26051622e16e06bf3))
* **internal:** codegen related update ([eeb9a01](https://github.com/ServalHQ/terraform-provider-serval/commit/eeb9a0153903910d441bfc02eb3b10d79f01bb1b))
* **internal:** codegen related update ([cca0fa6](https://github.com/ServalHQ/terraform-provider-serval/commit/cca0fa60bbc8ca09230773e7b7fa149e667d41e4))
* update SDK settings ([68669f7](https://github.com/ServalHQ/terraform-provider-serval/commit/68669f739abff3bd1f328f9273b87182e8825607))


### Documentation

* regenerate documentation and add missing app_resource_role and tag docs ([#29](https://github.com/ServalHQ/terraform-provider-serval/issues/29)) ([db07fcc](https://github.com/ServalHQ/terraform-provider-serval/commit/db07fccafa7c5fe5ce48d89f30ad440856631363))

## 0.24.1 (2026-03-26)

Full Changelog: [v0.24.0...v0.24.1](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.24.0...v0.24.1)

## 0.24.0 (2026-03-24)

Full Changelog: [v0.23.1...v0.24.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.23.1...v0.24.0)

### Features

* **api:** manual updates ([3d5613e](https://github.com/ServalHQ/terraform-provider-serval/commit/3d5613ef37e65f138abb0e74f249ff23199bee60))
* **api:** manual updates ([90c611e](https://github.com/ServalHQ/terraform-provider-serval/commit/90c611ee65f92968fd95cb83f0edb21f98b82391))
* **api:** manual updates ([0dd6847](https://github.com/ServalHQ/terraform-provider-serval/commit/0dd684795522ec4649a313be3b0277e25e4b97d3))


### Bug Fixes

* improve linking behavior when developing on a branch not in the Go SDK ([7bf9549](https://github.com/ServalHQ/terraform-provider-serval/commit/7bf9549f572fb1279f9b89713940223a9e99c7af))
* improved workflow for developing on branches ([d996341](https://github.com/ServalHQ/terraform-provider-serval/commit/d99634186a3e75b066f20b3fbe5ae03b0bfebb28))
* no longer require an API key when building on production repos ([06ebeb9](https://github.com/ServalHQ/terraform-provider-serval/commit/06ebeb9b6f08967d74b3df2e7ca63b6bb9103c70))
* patch style requests should never send empty json body for objects ([da21524](https://github.com/ServalHQ/terraform-provider-serval/commit/da21524e2ecbbd5ae9f66a5186495a9652995ee9))


### Chores

* **docs:** update terraform-plugin-docs to v0.24.0 ([d8cb311](https://github.com/ServalHQ/terraform-provider-serval/commit/d8cb311ac4cfc2d939e9449a53284c73abaae6a2))
* **internal:** tweak CI branches ([fcc7669](https://github.com/ServalHQ/terraform-provider-serval/commit/fcc76691e01619a421963a2034eba5493db4b338))
* **internal:** update gitignore ([62b857e](https://github.com/ServalHQ/terraform-provider-serval/commit/62b857ec31885fe88937ca134e6fe285bd088f92))

## 0.23.1 (2026-02-28)

Full Changelog: [v0.23.0...v0.23.1](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.23.0...v0.23.1)

## 0.23.0 (2026-02-27)

Full Changelog: [v0.22.1...v0.23.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.22.1...v0.23.0)

### Features

* **api:** manual updates ([7ac3aad](https://github.com/ServalHQ/terraform-provider-serval/commit/7ac3aade7c2c8904fbbdc95ad1a6e78a358e9e4c))


### Chores

* **internal:** bump mock server version ([ba550ad](https://github.com/ServalHQ/terraform-provider-serval/commit/ba550ad903aef4a4a99092617cc0b17e929eeee8))
* **internal:** version bump ([f506c4f](https://github.com/ServalHQ/terraform-provider-serval/commit/f506c4f8645634444b0fef2ddea744bdd1fc92f1))

## 0.22.1 (2026-02-27)

Full Changelog: [v0.22.0...v0.22.1](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.22.0...v0.22.1)

### Bug Fixes

* spurious update plans for float attributes after import ([c4b2ba2](https://github.com/ServalHQ/terraform-provider-serval/commit/c4b2ba2361d5ab74ef6043af587c5a43668126a9))


### Chores

* **internal:** codegen related update ([7489154](https://github.com/ServalHQ/terraform-provider-serval/commit/7489154f9f0ad22bbe67802ac3d0da12ca621caf))
* **internal:** remove mock server code ([bc2ee5a](https://github.com/ServalHQ/terraform-provider-serval/commit/bc2ee5a9ea61a3036b400a9f7a645cd84f7ec2cf))
* **internal:** version bump ([f6b6567](https://github.com/ServalHQ/terraform-provider-serval/commit/f6b656783cc4fbe88786adf791a963055a787378))

## 0.22.0 (2026-02-27)

Full Changelog: [v0.21.3...v0.22.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.21.3...v0.22.0)

### Features

* **api:** manual updates ([005660a](https://github.com/ServalHQ/terraform-provider-serval/commit/005660a003c8919be13049aa1b7a9f64175e33cc))


### Chores

* **internal:** codegen related update ([9b02dc9](https://github.com/ServalHQ/terraform-provider-serval/commit/9b02dc954f94f61f1beb7c6cf7cc946f72c0f14f))
* **internal:** codegen related update ([e18a2e3](https://github.com/ServalHQ/terraform-provider-serval/commit/e18a2e3fb5b637d9fcb06f23af7b2c0569ea82b7))

## 0.21.3 (2026-02-27)

Full Changelog: [v0.21.2...v0.21.3](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.21.2...v0.21.3)

### Bug Fixes

* use write count instead of loop index for list-of-objects comma separator ([#72](https://github.com/ServalHQ/terraform-provider-serval/issues/72)) ([00dadfc](https://github.com/ServalHQ/terraform-provider-serval/commit/00dadfcde9ae5db6617d9f7f64a74f067dd76d30))

## 0.21.2 (2026-02-26)

Full Changelog: [v0.21.1...v0.21.2](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.21.1...v0.21.2)

### Bug Fixes

* eliminate spurious diffs on serval_group resources ([#70](https://github.com/ServalHQ/terraform-provider-serval/issues/70)) ([9dfbb40](https://github.com/ServalHQ/terraform-provider-serval/commit/9dfbb4080cd56946f60c2e14b2d387a1ebf20343))

## 0.21.1 (2026-02-26)

Full Changelog: [v0.21.0...v0.21.1](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.21.0...v0.21.1)

### Bug Fixes

* use HCL library's own string escaping to prevent parse failures ([#68](https://github.com/ServalHQ/terraform-provider-serval/issues/68)) ([4a563b5](https://github.com/ServalHQ/terraform-provider-serval/commit/4a563b5d07a05850316420d2bdb5913d855b6f18))

## 0.21.0 (2026-02-12)

Full Changelog: [v0.20.0...v0.21.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.20.0...v0.21.0)

### Features

* **api:** manual updates ([e42c1a4](https://github.com/ServalHQ/terraform-provider-serval/commit/e42c1a47f9ed6eca043741445021aa40b85d48d5))
* direct state and HCL generation bypassing OpenTofu import ([#65](https://github.com/ServalHQ/terraform-provider-serval/issues/65)) ([f6b98d4](https://github.com/ServalHQ/terraform-provider-serval/commit/f6b98d41523fda63b45a6603d3c3aadcbe0f61c4))

## 0.20.0 (2026-02-08)

Full Changelog: [v0.19.2...v0.20.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.19.2...v0.20.0)

### Features

* **api:** manual updates ([4f2f3db](https://github.com/ServalHQ/terraform-provider-serval/commit/4f2f3db452e2c9bacf7320c011d031609f91f048))
* eliminate two-phase prefetch using team-scoped approval procedure endpoints ([#64](https://github.com/ServalHQ/terraform-provider-serval/issues/64)) ([a11d9ed](https://github.com/ServalHQ/terraform-provider-serval/commit/a11d9ed53dfd813ab31cf0cd74d2af213df44201))

## 0.19.2 (2026-02-07)

Full Changelog: [v0.19.1...v0.19.2](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.19.1...v0.19.2)

### Reverts

* remove ApprovalStep.id optional workaround ([#60](https://github.com/ServalHQ/terraform-provider-serval/issues/60)) ([86d38a8](https://github.com/ServalHQ/terraform-provider-serval/commit/86d38a8eb216468186ae2ad7e958585bf9e4ee5b))

## 0.19.1 (2026-01-31)

Full Changelog: [v0.19.0...v0.19.1](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.19.0...v0.19.1)

### Bug Fixes

* make ApprovalStep.id optional to fix OpenTofu import config generation ([#57](https://github.com/ServalHQ/terraform-provider-serval/issues/57)) ([fc6cdad](https://github.com/ServalHQ/terraform-provider-serval/commit/fc6cdaddafde3b69e35b4ddeb1440c7e5fd83c16))
* make ApprovalStep.id optional to fix OpenTofu import config generation ([#59](https://github.com/ServalHQ/terraform-provider-serval/issues/59)) ([24edc0c](https://github.com/ServalHQ/terraform-provider-serval/commit/24edc0c820e79d2c90f46514a1a03c6ce4f1d95b))

## 0.19.0 (2026-01-30)

Full Changelog: [v0.18.0...v0.19.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.18.0...v0.19.0)

### Features

* **api:** manual updates ([f525010](https://github.com/ServalHQ/terraform-provider-serval/commit/f5250100be8cef73084ba0504aeba29bba981050))

## 0.18.0 (2026-01-30)

Full Changelog: [v0.17.0...v0.18.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.17.0...v0.18.0)

### Features

* **api:** manual updates ([28e9e19](https://github.com/ServalHQ/terraform-provider-serval/commit/28e9e194addd17f71b2e857a682d7c7df8750d7e))
* **api:** manual updates ([a0248fe](https://github.com/ServalHQ/terraform-provider-serval/commit/a0248feeb0a0542e35e29a74e13501a43fdfccc5))
* **api:** manual updates ([51ea975](https://github.com/ServalHQ/terraform-provider-serval/commit/51ea975802d9bb19183f3dc9378a8d5c7122b1bc))
* **api:** manual updates ([89c19b7](https://github.com/ServalHQ/terraform-provider-serval/commit/89c19b7e90ce304d306295ad05bd104979936b06))
* **api:** manual updates ([1e8e806](https://github.com/ServalHQ/terraform-provider-serval/commit/1e8e8064d6c9ca8e40a575d1b49d615f00d467f2))
* **api:** manual updates ([008ecd1](https://github.com/ServalHQ/terraform-provider-serval/commit/008ecd194d99a1f0e0a740f104d6ada9b1428a37))
* **api:** manual updates ([1d90387](https://github.com/ServalHQ/terraform-provider-serval/commit/1d903873597eb07b4e4bff869a89699b1ed57acc))

## 0.17.0 (2026-01-29)

Full Changelog: [v0.16.2...v0.17.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.16.2...v0.17.0)

### Features

* **api:** manual updates ([a18023d](https://github.com/ServalHQ/terraform-provider-serval/commit/a18023d4123ce8a354014bc3a0db13fe8835eb73))
* **api:** manual updates ([fc1243e](https://github.com/ServalHQ/terraform-provider-serval/commit/fc1243e85d5fda5c2082981c72cc27200be8ac42))
* **api:** manual updates ([0240d9d](https://github.com/ServalHQ/terraform-provider-serval/commit/0240d9dce63db63972fb9db1dfd622b7e46b068c))

## 0.16.2 (2026-01-29)

Full Changelog: [v0.16.1...v0.16.2](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.16.1...v0.16.2)

### Bug Fixes

* use Unmarshal instead of UnmarshalComputed in cache loading ([#52](https://github.com/ServalHQ/terraform-provider-serval/issues/52)) ([754aefd](https://github.com/ServalHQ/terraform-provider-serval/commit/754aefd563979966e8067ef4158013937467c4f9))

## 0.16.1 (2026-01-29)

Full Changelog: [v0.16.0...v0.16.1](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.16.0...v0.16.1)

## 0.16.0 (2026-01-29)

Full Changelog: [v0.15.2...v0.16.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.15.2...v0.16.0)

### Features

* Add cache fast path to skip API lookups when item already cached ([#49](https://github.com/ServalHQ/terraform-provider-serval/issues/49)) ([9fb98b6](https://github.com/ServalHQ/terraform-provider-serval/commit/9fb98b60a5acb402799c794c820038604f1eacf3))


### Bug Fixes

* Disable response body logging and upgrade to serval-go v0.10.0 ([#47](https://github.com/ServalHQ/terraform-provider-serval/issues/47)) ([afe02ec](https://github.com/ServalHQ/terraform-provider-serval/commit/afe02ec9896a985bc4ceb8709631d3dfe6b2c9bf))

## 0.15.2 (2026-01-24)

Full Changelog: [v0.15.1...v0.15.2](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.15.1...v0.15.2)

### Bug Fixes

* prevent thundering herd in import cache ([#44](https://github.com/ServalHQ/terraform-provider-serval/issues/44)) ([cce880b](https://github.com/ServalHQ/terraform-provider-serval/commit/cce880b4f2d06433b280853e0a11b098e2af70c0))

## 0.15.1 (2026-01-24)

Full Changelog: [v0.15.0...v0.15.1](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.15.0...v0.15.1)

## 0.15.0 (2026-01-24)

Full Changelog: [v0.14.1...v0.15.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.14.1...v0.15.0)

### Features

* add resource caching to improve plan/apply performance ([#40](https://github.com/ServalHQ/terraform-provider-serval/issues/40)) ([6d342e2](https://github.com/ServalHQ/terraform-provider-serval/commit/6d342e206cc77cf689b1cc10fdeee309221b130f))

## 0.14.1 (2026-01-23)

Full Changelog: [v0.14.0...v0.14.1](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.14.0...v0.14.1)

## 0.14.0 (2026-01-23)

Full Changelog: [v0.13.0...v0.14.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.13.0...v0.14.0)

### Features

* **api:** manual updates ([7119aa0](https://github.com/ServalHQ/terraform-provider-serval/commit/7119aa0f20ea5358ec115d5d001013d70b0c9c90))

## 0.13.0 (2026-01-23)

Full Changelog: [v0.12.0...v0.13.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.12.0...v0.13.0)

### Features

* **api:** manual updates ([3de6fc1](https://github.com/ServalHQ/terraform-provider-serval/commit/3de6fc11ec4f38e47bf3f6e1283ca22dd003babf))

## 0.12.0 (2026-01-23)

Full Changelog: [v0.11.1...v0.12.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.11.1...v0.12.0)

### Features

* **api:** manual updates ([fba9766](https://github.com/ServalHQ/terraform-provider-serval/commit/fba97665d2655ef3a06be7df317d616617fc0626))

## 0.11.1 (2026-01-23)

Full Changelog: [v0.11.0...v0.11.1](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.11.0...v0.11.1)

### Chores

* bump serval-go from v0.7.1 to v0.8.0 ([#33](https://github.com/ServalHQ/terraform-provider-serval/issues/33)) ([4ac4b1a](https://github.com/ServalHQ/terraform-provider-serval/commit/4ac4b1adeb0769cc9e69a409d54b12fff937090b))

## 0.11.0 (2026-01-23)

Full Changelog: [v0.10.3...v0.11.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.10.3...v0.11.0)

### Features

* **api:** manual updates ([01f5ebb](https://github.com/ServalHQ/terraform-provider-serval/commit/01f5ebb0af55f8d8ade6efadb5b7ebd6bc709a1d))

## 0.10.3 (2026-01-23)

Full Changelog: [v0.10.2...v0.10.3](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.10.2...v0.10.3)

### Chores

* **internal:** codegen related update ([5fccc4f](https://github.com/ServalHQ/terraform-provider-serval/commit/5fccc4fd56f19a4b0f0fac21fe59d7bf30266944))

## 0.10.2 (2026-01-20)

Full Changelog: [v0.10.1...v0.10.2](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.10.1...v0.10.2)

### Documentation

* regenerate documentation and add missing app_resource_role and tag docs ([#29](https://github.com/ServalHQ/terraform-provider-serval/issues/29)) ([db07fcc](https://github.com/ServalHQ/terraform-provider-serval/commit/db07fccafa7c5fe5ce48d89f30ad440856631363))

## 0.10.1 (2026-01-20)

Full Changelog: [v0.10.0...v0.10.1](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.10.0...v0.10.1)

### Bug Fixes

* run go mod tidy to fix missing go.sum entries ([#27](https://github.com/ServalHQ/terraform-provider-serval/issues/27)) ([daf1b41](https://github.com/ServalHQ/terraform-provider-serval/commit/daf1b413e7a3403fa14e8a689a1bfd0756d694fa))

## 0.10.0 (2026-01-20)

Full Changelog: [v0.9.2...v0.10.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.9.2...v0.10.0)

### Features

* **api:** manual updates ([1113787](https://github.com/ServalHQ/terraform-provider-serval/commit/1113787343a416633a3fa0c786d41424ab80fa51))
* **api:** manual updates ([563c5b5](https://github.com/ServalHQ/terraform-provider-serval/commit/563c5b53fddc6e9a51e973dde40b30575be1f043))
* **api:** manual updates ([9292ca1](https://github.com/ServalHQ/terraform-provider-serval/commit/9292ca1612ef684a38be013163665ac71a4cfbbf))
* **api:** manual updates ([4494253](https://github.com/ServalHQ/terraform-provider-serval/commit/4494253d6afc17706b10b1c4d7416e385f1029c6))
* **api:** manual updates ([a590b18](https://github.com/ServalHQ/terraform-provider-serval/commit/a590b183d6f4eaba04ba7a82fcfa6f2f7ff96cd6))


### Bug Fixes

* correctly mark a subset of fields shared between create and update calls as required ([e437296](https://github.com/ServalHQ/terraform-provider-serval/commit/e437296b701c005b4d81c1a7d8d6d3433ed287fe))
* ensure derived request attribute schemas conform to the upstream configurability overrides ([16b7b71](https://github.com/ServalHQ/terraform-provider-serval/commit/16b7b7197a4670153df139da257519c6076b1163))
* ensure dynamic values always yield valid container inner values ([10a6b68](https://github.com/ServalHQ/terraform-provider-serval/commit/10a6b682215a7d4962a8c2b38be3e669f5932757))
* list style data sources should always have id value populated ([b010ec7](https://github.com/ServalHQ/terraform-provider-serval/commit/b010ec7da6d240b5257dc4b3523736a12bc42c7f))


### Chores

* bump dependency version ([efe4089](https://github.com/ServalHQ/terraform-provider-serval/commit/efe4089aedac1ca448380e19766a745c87f5e79b))
* ensure tests build as part of lint step ([4688320](https://github.com/ServalHQ/terraform-provider-serval/commit/4688320d18963ec9298c98aaabdd45ff23787fff))
* **internal:** address linter warnings ([cf4f611](https://github.com/ServalHQ/terraform-provider-serval/commit/cf4f611f7c23542dfb3948cab5bd174711c5cd7a))
* **internal:** codegen related update ([2177ad6](https://github.com/ServalHQ/terraform-provider-serval/commit/2177ad672a1bae7d5201fd6cc6a91de69764bdaf))
* **internal:** codegen related update ([0f701ad](https://github.com/ServalHQ/terraform-provider-serval/commit/0f701ad4d71b87648de932db627928ce4443e5e5))
* **internal:** update `actions/checkout` version ([b6f6683](https://github.com/ServalHQ/terraform-provider-serval/commit/b6f66830299671c1676f73d5e6f9b1cd3fd1478c))
* update Go SDK version ([bfca35b](https://github.com/ServalHQ/terraform-provider-serval/commit/bfca35b66b7d72c68b0b808aaa56bb9c93ee448f))

## 0.9.2 (2025-11-11)

Full Changelog: [v0.9.1...v0.9.2](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.9.1...v0.9.2)

## 0.9.1 (2025-11-11)

Full Changelog: [v0.9.0...v0.9.1](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.9.0...v0.9.1)

## 0.9.0 (2025-11-11)

Full Changelog: [v0.8.0...v0.9.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.8.0...v0.9.0)

### Features

* **user:** add email-based lookup for user data source ([#19](https://github.com/ServalHQ/terraform-provider-serval/issues/19)) ([940ccd4](https://github.com/ServalHQ/terraform-provider-serval/commit/940ccd4e3fcb25fdac9841d34fc9a547f8d6b36b))

## 0.8.0 (2025-11-11)

Full Changelog: [v0.7.1...v0.8.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.7.1...v0.8.0)

### Features

* **team:** add name and prefix-based lookup for team data source ([#17](https://github.com/ServalHQ/terraform-provider-serval/issues/17)) ([d5bb5f5](https://github.com/ServalHQ/terraform-provider-serval/commit/d5bb5f51b76da751a439df15c7a619f93404c5ed))

## 0.7.1 (2025-11-11)

Full Changelog: [v0.7.0...v0.7.1](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.7.0...v0.7.1)

## 0.7.0 (2025-11-10)

Full Changelog: [v0.6.2...v0.7.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.6.2...v0.7.0)

### Features

* **api:** manual updates ([a7430fe](https://github.com/ServalHQ/terraform-provider-serval/commit/a7430fec34ede0149fdd5deb32069e862f715347))


### Bug Fixes

* **client:** correctly encode map patches ([4f8a2f7](https://github.com/ServalHQ/terraform-provider-serval/commit/4f8a2f712d3cd7f8d9b4ca5fe4626ec2e1724cb7))
* **client:** correctly patch `null` -&gt; zero value ([94ce573](https://github.com/ServalHQ/terraform-provider-serval/commit/94ce5730e6181b6aac7b3d98b9718cdfb57e927f))


### Chores

* **internal:** refactor the apijson encoder ([964c047](https://github.com/ServalHQ/terraform-provider-serval/commit/964c047d656f1d37096e9884ab18b08c571bbe78))
* **internal:** update `interface{}` to `any` ([3f72e11](https://github.com/ServalHQ/terraform-provider-serval/commit/3f72e114e2c8caf5495aecb6ac117933ad7b1816))

## 0.6.2 (2025-10-17)

Full Changelog: [v0.6.1...v0.6.2](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.6.1...v0.6.2)

## 0.6.1 (2025-10-17)

Full Changelog: [v0.6.0...v0.6.1](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.6.0...v0.6.1)

## 0.6.0 (2025-10-17)

Full Changelog: [v0.5.1...v0.6.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.5.1...v0.6.0)

### Features

* **api:** manual updates ([7e721a6](https://github.com/ServalHQ/terraform-provider-serval/commit/7e721a6090e0e118367153f7d744f4022ed69dbf))

## 0.5.1 (2025-10-16)

Full Changelog: [v0.5.0...v0.5.1](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.5.0...v0.5.1)

## 0.5.0 (2025-10-16)

Full Changelog: [v0.4.1...v0.5.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.4.1...v0.5.0)

### Features

* **api:** manual updates ([2e4d950](https://github.com/ServalHQ/terraform-provider-serval/commit/2e4d950812749fe36e3fca8d2f47fc73e00b0aba))


### Bug Fixes

* correctly detect more ID attributes for data sources ([ceaf32b](https://github.com/ServalHQ/terraform-provider-serval/commit/ceaf32b6ed7c2b58b596184ca5cbae8d8a5115ed))

## 0.4.1 (2025-10-01)

Full Changelog: [v0.4.0...v0.4.1](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.4.0...v0.4.1)

### Chores

* **internal:** codegen related update ([99a4c3a](https://github.com/ServalHQ/terraform-provider-serval/commit/99a4c3a89a79ad1c01a7916078a3d62544ceaaf1))

## 0.4.0 (2025-09-30)

Full Changelog: [v0.3.0...v0.4.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.3.0...v0.4.0)

### Features

* added capability for `dynamicvalidator` to do arbitrary semantic equivalence check ([b0ce64c](https://github.com/ServalHQ/terraform-provider-serval/commit/b0ce64ca5036f3e82e6fb6354dd1b07d18334a0f))
* **api:** manual updates ([b47776c](https://github.com/ServalHQ/terraform-provider-serval/commit/b47776c909c07953c6a70e978f9b66d18670b419))
* **api:** manual updates ([8431acd](https://github.com/ServalHQ/terraform-provider-serval/commit/8431acdab02d118da1aa7f9cab53b0b47a586332))
* **api:** manual updates ([6f2dd65](https://github.com/ServalHQ/terraform-provider-serval/commit/6f2dd65e99c2654d596bba2beba7e0c6eb12f87a))


### Chores

* update SDK settings ([5aa450a](https://github.com/ServalHQ/terraform-provider-serval/commit/5aa450a314fe4b8b624355a9d61fbe74dafee32d))

## 0.3.0 (2025-09-30)

Full Changelog: [v0.2.0...v0.3.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.2.0...v0.3.0)

### Features

* **api:** manual updates ([7e420c0](https://github.com/ServalHQ/terraform-provider-serval/commit/7e420c0cf4cf845d4686ede745dfb76999da6d7f))
* **api:** manual updates ([71bd077](https://github.com/ServalHQ/terraform-provider-serval/commit/71bd07784baa51839692b0f9df1c69c2d5a7a321))
* **internal:** support CustomMarshaler interface for encoding types ([1cdf439](https://github.com/ServalHQ/terraform-provider-serval/commit/1cdf439639612ce6c6c4623bd6bc3be76e596610))


### Bug Fixes

* bugfix for setting JSON keys with special characters ([a72075c](https://github.com/ServalHQ/terraform-provider-serval/commit/a72075c55abf114d2fd3355ee365b457cf90814a))


### Chores

* do not install brew dependencies in ./scripts/bootstrap by default ([f2b3ff0](https://github.com/ServalHQ/terraform-provider-serval/commit/f2b3ff0e2f28b45e53af290c31711e2a10aa54d4))
* ensure `tfplugindocs` always use `/var/tmp` for compilation on linux ([72fad97](https://github.com/ServalHQ/terraform-provider-serval/commit/72fad97d84e605428f1d6e484beb323edea3eee5))

## 0.2.0 (2025-09-02)

Full Changelog: [v0.1.0...v0.2.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.1.0...v0.2.0)

### Features

* **api:** update via SDK Studio ([a0f2c63](https://github.com/ServalHQ/terraform-provider-serval/commit/a0f2c63ff498cf4abf77a2e83c3180f6641b72d8))
* **api:** update via SDK Studio ([2b6a003](https://github.com/ServalHQ/terraform-provider-serval/commit/2b6a00368d8e8f455d5f0615090be17f177ef1d2))

## 0.1.0 (2025-09-02)

Full Changelog: [v0.0.1...v0.1.0](https://github.com/ServalHQ/terraform-provider-serval/compare/v0.0.1...v0.1.0)

### Features

* **api:** update via SDK Studio ([57337d0](https://github.com/ServalHQ/terraform-provider-serval/commit/57337d05e80108b2edd2602837ffef49557677ae))
* **api:** update via SDK Studio ([652e9cd](https://github.com/ServalHQ/terraform-provider-serval/commit/652e9cd4aa679af8983cd220ab75b2d8dc7caaf4))
* **api:** update via SDK Studio ([7384a4d](https://github.com/ServalHQ/terraform-provider-serval/commit/7384a4d3949e1bcfa1fc819b830923738a9f46a1))
* **api:** update via SDK Studio ([84de47b](https://github.com/ServalHQ/terraform-provider-serval/commit/84de47be0e1c094d9950702ce6dd8c6625cf4fd8))
* **api:** update via SDK Studio ([e4faf09](https://github.com/ServalHQ/terraform-provider-serval/commit/e4faf091a790faeffec72bb01d2e367c0f97350c))
* **api:** update via SDK Studio ([88e9938](https://github.com/ServalHQ/terraform-provider-serval/commit/88e9938ca57bb648a41e07b10b344bfe9f02b015))
* **api:** update via SDK Studio ([2e4a46b](https://github.com/ServalHQ/terraform-provider-serval/commit/2e4a46b0283298bf5b303d238aa9bfde2a7f8426))
* **api:** update via SDK Studio ([2cbff8b](https://github.com/ServalHQ/terraform-provider-serval/commit/2cbff8b58f0c142c39570ace1be6c3eb0d54025e))
* **api:** update via SDK Studio ([f6e83de](https://github.com/ServalHQ/terraform-provider-serval/commit/f6e83de950972998c5779956c04e1b379c6e356b))
* **api:** update via SDK Studio ([b4981a5](https://github.com/ServalHQ/terraform-provider-serval/commit/b4981a58654362f50e9986b6489c891d7022c27d))
* **api:** update via SDK Studio ([d32b7ad](https://github.com/ServalHQ/terraform-provider-serval/commit/d32b7ad112e64a85a366de31a66bd7c04734fa66))
* **api:** update via SDK Studio ([d016b36](https://github.com/ServalHQ/terraform-provider-serval/commit/d016b36f8e4bf7ee3536ae2dd16956bb60a69b1f))
* **api:** update via SDK Studio ([eb189f1](https://github.com/ServalHQ/terraform-provider-serval/commit/eb189f159e75248c8fab82aae78cb40bcb5a09c2))
* **api:** update via SDK Studio ([8c98a75](https://github.com/ServalHQ/terraform-provider-serval/commit/8c98a75233faa73f663e05dab82a449f0545d528))
* **api:** update via SDK Studio ([8e06891](https://github.com/ServalHQ/terraform-provider-serval/commit/8e0689136542df4e26bd9882e7429a1dc833b7f9))
* **api:** update via SDK Studio ([ccff8b3](https://github.com/ServalHQ/terraform-provider-serval/commit/ccff8b3a93c1bde606a0c8e48549fc45646bdcbf))
* **api:** update via SDK Studio ([74e464d](https://github.com/ServalHQ/terraform-provider-serval/commit/74e464d484dd45c53ca78df3d861c41f2cd93820))
* **api:** update via SDK Studio ([70d62dd](https://github.com/ServalHQ/terraform-provider-serval/commit/70d62ddc3a1226f338f772555ed82e4f01f78c91))
* **api:** update via SDK Studio ([9344709](https://github.com/ServalHQ/terraform-provider-serval/commit/9344709aef02f556b0f466e17c928da29f432b98))
* **api:** update via SDK Studio ([a8783ab](https://github.com/ServalHQ/terraform-provider-serval/commit/a8783ab5eac8ef3b628f397a31fb1070d0ff8294))
* **api:** update via SDK Studio ([15a1f90](https://github.com/ServalHQ/terraform-provider-serval/commit/15a1f900da879475e756b3d460928744aa707314))
* **api:** update via SDK Studio ([f7540a5](https://github.com/ServalHQ/terraform-provider-serval/commit/f7540a56566901af514ea86f79836d8aba73e56a))
* **api:** update via SDK Studio ([b256c16](https://github.com/ServalHQ/terraform-provider-serval/commit/b256c165aaad8ecbf103918facdeb6a24b530add))
* **api:** update via SDK Studio ([e0b0b87](https://github.com/ServalHQ/terraform-provider-serval/commit/e0b0b879d6309476aaf89354ccafe71c1257c61c))
* **api:** update via SDK Studio ([4c9125f](https://github.com/ServalHQ/terraform-provider-serval/commit/4c9125f18f3620f3b0f5b7767bd0263f1a120925))
* **api:** update via SDK Studio ([8895fe1](https://github.com/ServalHQ/terraform-provider-serval/commit/8895fe1083e4a729b884494a7378aaa8654182a0))
* **api:** update via SDK Studio ([fcbaa13](https://github.com/ServalHQ/terraform-provider-serval/commit/fcbaa134989171b4a131200a7223064e3b3b6c48))
* **api:** update via SDK Studio ([a13141e](https://github.com/ServalHQ/terraform-provider-serval/commit/a13141e85564478968402dbe48e3aa62dca8dcc1))
* **api:** update via SDK Studio ([e0777d8](https://github.com/ServalHQ/terraform-provider-serval/commit/e0777d8e2cb1eafbf61ca538a2bbb01c097c839e))
* **api:** update via SDK Studio ([4b258c0](https://github.com/ServalHQ/terraform-provider-serval/commit/4b258c0eac00d367d80b66c299c429d644963a0b))
* **api:** update via SDK Studio ([adee1f5](https://github.com/ServalHQ/terraform-provider-serval/commit/adee1f5087c150b4eebeeeac21bca5d6f52d95b6))
* **api:** update via SDK Studio ([3e0ae35](https://github.com/ServalHQ/terraform-provider-serval/commit/3e0ae35ffb616e904b5926eabf873cf28b78a411))
* **api:** update via SDK Studio ([25d8227](https://github.com/ServalHQ/terraform-provider-serval/commit/25d8227d2475f6e57ff52e0d6210cab030c68874))
* **api:** update via SDK Studio ([c1c07c0](https://github.com/ServalHQ/terraform-provider-serval/commit/c1c07c0940beccafac2793d8ed0739a644571adb))
* **api:** update via SDK Studio ([f3a3947](https://github.com/ServalHQ/terraform-provider-serval/commit/f3a39475758febb97a991e381b8f7a76161055d8))
* **api:** update via SDK Studio ([57ff5ba](https://github.com/ServalHQ/terraform-provider-serval/commit/57ff5ba0e7d41da3276e36b0902d616b7d5e0ee4))
* **api:** update via SDK Studio ([879aae7](https://github.com/ServalHQ/terraform-provider-serval/commit/879aae704e5872b6b7e68cf1d82e4f2d24f784d2))


### Bug Fixes

* properly handle null nested objects in customfield marshaling ([25aa57e](https://github.com/ServalHQ/terraform-provider-serval/commit/25aa57ee199fc0c815b5d6097e06abee6414658d))


### Chores

* configure new SDK language ([0076001](https://github.com/ServalHQ/terraform-provider-serval/commit/0076001b4e89938bb5a45bb26051622e16e06bf3))
* **internal:** codegen related update ([eeb9a01](https://github.com/ServalHQ/terraform-provider-serval/commit/eeb9a0153903910d441bfc02eb3b10d79f01bb1b))
* **internal:** codegen related update ([cca0fa6](https://github.com/ServalHQ/terraform-provider-serval/commit/cca0fa60bbc8ca09230773e7b7fa149e667d41e4))
* update SDK settings ([68669f7](https://github.com/ServalHQ/terraform-provider-serval/commit/68669f739abff3bd1f328f9273b87182e8825607))
