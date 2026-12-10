# Provider release pipeline

API snapshot updates and customer releases are separate pull requests. Merging a
snapshot PR updates provider source. Intentionally merging a release PR authorizes
publication of its version from that exact merge commit. Do not enable auto-merge
on a release PR.

## Flow and ownership

```mermaid
flowchart TD
  subgraph mono["ServalHQ/mono — private repository"]
    api["PAPI definitions and handlers"] --> spec["Existing OpenAPI generation and postprocessing"]
    spec --> upstream["Reviewed, committed public specs on main"]
    upstream --> sync["GitHub Actions: spec change, weekly catch-up or manual sync"]
    sync --> generation["Pin both repo SHAs; copy two specs and provenance; run provider scripts/generate"]
  end
  subgraph provider["ServalHQ/terraform-provider-serval — public repository"]
    generation --> refresh["One rolling API-refresh PR"]
    refresh --> review["Existing provider CI and review"]
    local["Catalog, generator or shared-runtime PR"] --> review
    review --> main["Provider main"]
    main --> prepare["GitHub Actions: weekly or manual release-please"]
    prepare --> releasepr["Release PR: version and changelog"]
    releasepr --> tests["Exact-candidate generation, unit, Terraform fixture and packaging checks"]
    tests --> decision["Maintainer reviews and merges release PR"]
    decision --> merged["GitHub Actions: validate exact merge SHA"]
    merged --> build["Existing GoReleaser: build ZIPs, sign checksums, upload draft"]
    build --> assets["Verify signed artifacts, then publish GitHub Release"]
    live["Manual live acceptance on private-network test runner"] -. "Evidence for release review" .-> decision
  end
  subgraph distribution["Terraform Registry and customer installation"]
    assets --> webhook["Existing Registry release webhook"]
    webhook --> registry["Ingest version, signatures, platforms and versioned docs"]
    registry --> verify["GitHub Actions: wait for ingestion; fresh init and schema load"]
    registry --> users["terraform init selects by constraints and lock file"]
  end
```

The GitHub Actions workflows live in the repository that owns each operation:

| Location | Responsibility |
| --- | --- |
| mono `.github/workflows/terraform-provider-sync.yaml` | Snapshot sync on committed spec changes, Monday catch-up and manual invocation |
| mono `.github/scripts/sync_terraform_provider.py` | Copy allowlisted public snapshots, record provenance and safely update one provider PR |
| Provider `spec/`, `terraform.yaml`, `tools/`, `internal/` | Existing generation inputs, generators, shared runtime and generated provider |
| Provider `scripts/generate` | Existing reproducible client, Terraform, examples and documentation generation |
| Provider `.github/workflows/prepare-release.yml` | Weekly/manual version and changelog PR preparation |
| Provider `.github/workflows/release-checks.yml` | Reusable exact-commit validation before publication |
| Provider `.github/workflows/release-merged.yml` | Resolve the intentionally merged release PR and invoke publication |
| Provider `.github/workflows/publish-release.yml`, `.goreleaser.yml` | Existing packaging/signing path, now gated and published from a complete draft |
| Provider `.github/workflows/live-acceptance.yml` | Explicit live testing of a reviewed SHA against a disposable test deployment |
| Provider `scripts/verify-registry-release` | Check Registry ingestion/docs/latest, then install and load the released provider |
| Terraform Registry | Existing GitHub integration, version metadata, download metadata and versioned documentation |

## Snapshot updates

Mono owns the API contract and already checks that its committed postprocessed
OpenAPI files match generation. The sync consumes those committed files; it does
not rebuild mono or add a second OpenAPI generator. It records the exact mono
commit, original paths and SHA-256 hashes in `spec/provenance.json`.

Both specs come from the same mono commit. Generation uses an exact provider base
commit and the existing provider scripts. It never edits `terraform.yaml` or adds
new Terraform exposure automatically. A changed API can require a separate catalog
or compatibility mapping edit before generation succeeds.

Multiple API changes update one `automation/openapi-sync` PR. Unchanged spec bytes
produce no provenance-only PR. A stale event cannot roll the snapshots backward.
If provider main advances during generation, the workflow stops so a retry can
regenerate against the new catalog and tools. The write job does not execute
provider code; it only applies validated generated output with a scoped bot token.

## Release preparation and versions

Prepare Release runs Mondays at 15:23 UTC and supports manual dispatch for an
urgent fix. Release Please updates one `release-please--branches--main` PR with
the proposed stable version and changelog. Runtime, catalog, generator and API
snapshot changes all participate. A spec change alone never publishes a release.

The first-stable configuration proposes `1.0.0` while no stable major version has
been published. The existing `0.26.0` manifest remains the baseline until that
release PR is reviewed and merged. Merely merging the pipeline implementation
does not authorize `1.0.0`. Subsequent releases use Release Please's normal SemVer
rules and conventional commits (`fix`, `feat`, and `!`/`BREAKING CHANGE`).

Review the generated version and notes before merging. Additive Terraform behavior
normally warrants a minor release, compatible fixes a patch, and breaking schema,
state or configuration changes a major release after 1.0. An API diff cannot
decide Terraform compatibility automatically. Document deliberate removals and
migration steps; a major release is allowed to break compatibility.

The visible `chore` changelog section makes snapshot-only updates eligible for a
patch proposal. Reviewers must classify added or breaking Terraform behavior
before merging the snapshot PR, using `feat` or `BREAKING CHANGE` as appropriate,
then confirm the resulting version in the release PR.

Release Please uses `GITHUB_TOKEN`, whose generated PRs do not trigger ordinary
PR workflows. Prepare Release therefore explicitly validates the PR's exact head
and posts the `release-candidate` commit status. After intentional merge, Release
Merged PR validates the exact merge SHA again and directly calls the reusable
publisher. It does not rely on a token-created tag triggering another workflow.

## Tests and what they establish

| Stage | Existing checks reused / new checks | Evidence |
| --- | --- | --- |
| Mono API PR | Existing OpenAPI generation drift check | Committed public contract matches generation |
| Snapshot sync | New copy/provenance, allowed-path, stale-base and rolling-branch checks; existing `scripts/generate` | Snapshot and generated provider derive from identified inputs |
| Provider PR and candidate | Existing generated-output checks, client/catalog/runtime/codec tests, provider build and example validation | Deterministic generation and internal behavior |
| Candidate Terraform tests | Existing real Terraform CLI tests against local HTTP fixtures | CRUD, import, drift, unknown/null/empty values, state handling and lookup behavior |
| Live acceptance | Existing opt-in lifecycle and linked-role suites, now exposed through a manual workflow | Selected behavior against the configured backend and credentials |
| Before publication | Existing GoReleaser packaging/signing, plus draft artifact verification | Complete signed packages exist before the release is public |
| After publication | New Registry poll and clean direct-install smoke test | Customers can resolve/install this version and Terraform can load its schemas |

The acceptance wrapper fails if no selected tests run or if a selected test skips.
Ordinary CI requires no Serval credentials. Live acceptance is separate: fixture
tests and a source SHA do not prove that required APIs are deployed. Run the live
suite for a release that depends on changed backend behavior and attach its exact
SHA/run evidence to the release PR.

The live suites create and delete test objects. They deliberately accept only
explicit disposable test-deployment URLs, not production. They do not establish
full Okta synchronization or external AWS provisioning. See the existing
[acceptance guide](../internal/acceptance/README.md) for coverage and fixtures.

## Activation

1. Land the provider workflows before enabling mono snapshot sync. Leave the
   existing Registry integration and signing key in place.
2. Configure mono's dedicated `terraform-provider-sync` environment and scoped
   GitHub App credentials according to its sync documentation. The public provider
   repository receives no credential that reads the private monorepo.
3. Allow provider GitHub Actions to create pull requests. Keep release PRs under
   maintainer review and inspect their `release-candidate` status before merging.
   Do not make that status a globally required main-branch check: ordinary PRs
   do not receive it. The publication workflow itself always requires validation
   of the exact merge commit, independent of branch-protection settings.
4. Preserve the existing signing secrets: `SERVAL_GPG_SIGNING_KEY` and
   `SERVAL_GPG_SIGNING_PASSWORD` (existing `GPG_SIGNING_KEY` /
   `GPG_SIGNING_PASSWORD` fallbacks remain supported).
5. For live tests, configure `TERRAFORM_ACCEPTANCE_RUNNER` as JSON labels including
   `self-hosted` and `linux` for a trusted runner with test-deployment network
   access. Restrict the `terraform-provider-acceptance` environment to the trusted
   main workflow and require approval of the reviewed candidate SHA. Store its
   fixture values as `SERVAL_TEST_*` environment variables and credentials as
   environment secrets, matching the acceptance guide. The workflow fails early
   if the runner configuration is absent.

The implementation does not provision a GitHub App, runner, environment, signing
key, test fixtures or Registry account. Validate this configuration before calling
the automation enabled. Repository rules should restrict release tags and release
workflow changes to maintainers.

Manual release tags must point to commits containing this pipeline. GitHub runs
the workflow from the tagged commit; tagging an older historical commit can run
its older, ungated workflow. Code in main cannot retroactively change that behavior.

## Recovery and verification

Before publication, a failed check leaves no public release. A failed build or
upload can leave a tag and draft; rerun the failed workflow or dispatch Release
Merged PR with the same merged release PR number. The tag must still point to the
same SHA. Never move it to a new candidate.

After publication, Registry verification can still fail or time out. The release
is already public in that case. Inspect the Registry webhook/ingestion status and
rerun verification; do not rebuild or replace the published assets. A publisher
retry recognizes an existing public release and only verifies it. Fixes to a
published provider require a new version.

Verify an existing stable release without a publishing action:

```sh
./scripts/verify-registry-release 1.0.0 --expect-latest
```

For an older version or an RC, omit `--expect-latest`. The script uses a temporary
configuration with an exact version constraint, direct Registry installation,
no local overrides/cache, and no Serval credentials. `--signing-key-id` can require
the expected 16-character GPG key ID. It does not run Terraform apply or call the
Serval backend.

GitHub Latest and Terraform Registry latest are independent. Publishing stable
`1.0.0` makes it eligible for ordinary version constraints after ingestion; changing
RC metadata does not turn `1.0.0-rc.1` into a stable version. Existing valid lock
files retain their selected versions unless users upgrade. `terraform init
-upgrade` still obeys configured version constraints; there is no implicit ban on
crossing a major version.

Mono's exporter has its own compatible provider pin. Publishing this provider does
not upgrade `serval tf pull` output. That exporter migration is a separate change;
it is not required for customers who author their own successor-provider HCL.
