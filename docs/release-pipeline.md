# Provider release pipeline

Provider changes adopt newer API snapshots when needed. A maintainer requests
release preparation on demand, then reviews and merges the resulting release PR
to authorize publication from its exact merge commit. Do not enable auto-merge
on a release PR. API changes and ordinary provider PR merges do not prepare or
publish releases automatically.

## Flow and ownership

```mermaid
flowchart TD
  subgraph mono["ServalHQ/mono — private repository"]
    api["PAPI definitions and handlers"] --> spec["Existing OpenAPI generation and postprocessing"]
    spec --> upstream["Reviewed, committed public specs on main"]
  end
  subgraph provider["ServalHQ/terraform-provider-serval — public repository"]
    adopt["Engineer selects a needed mono revision<br/>Update pinned specs and provenance; run scripts/generate"]
    adopt --> change["Provider change PR"]
    local["Catalog, generator or shared-runtime fix<br/>Keep current specs unless an update is needed"] --> change
    change --> review["Existing provider CI and human review"]
    review --> main["Provider main"]
    main --> prepare["Maintainer dispatches Prepare Release on main<br/>GitHub Actions runs Release Please"]
    prepare --> releasepr["Release PR: version and changelog"]
    releasepr --> tests["Exact-candidate generation, unit, Terraform fixture and packaging checks"]
    tests --> decision["Maintainer reviews and merges release PR"]
    decision --> merged["GitHub Actions: validate exact merge SHA"]
    merged --> build["Existing GoReleaser: build ZIPs, sign checksums, upload draft"]
    build --> assets["Verify signed artifacts, then publish GitHub Release"]
    live["Manual live acceptance on private-network test runner"] -. "Evidence for release review" .-> decision
    verify["GitHub Actions: wait for ingestion; fresh init and schema load"]
  end
  subgraph distribution["Terraform Registry and customer installation"]
    assets --> webhook["Existing Registry release webhook"]
    webhook --> registry["Ingest version, signatures, platforms and versioned docs"]
    registry --> verify
    registry --> users["terraform init selects by constraints and lock file"]
  end
  upstream -->|"Intentional API adoption"| adopt
```

The GitHub Actions workflows live in the repository that owns each operation:

| Location | Responsibility |
| --- | --- |
| mono public API definitions and generation | Produce the committed public API contracts selected for a provider change |
| Provider `spec/`, `terraform.yaml`, `tools/`, `internal/` | Existing generation inputs, generators, shared runtime and generated provider |
| Provider `scripts/generate` | Existing reproducible client, Terraform, examples and documentation generation |
| Provider `.github/workflows/prepare-release.yml` | On-demand version and changelog PR preparation through `workflow_dispatch` |
| Provider `.github/workflows/release-checks.yml` | Reusable exact-commit validation before publication |
| Provider `.github/workflows/release-merged.yml` | Resolve the intentionally merged release PR and invoke publication |
| Provider `.github/workflows/publish-release.yml`, `.goreleaser.yml` | Existing packaging/signing path, now gated and published from a complete draft |
| Provider `.github/workflows/live-acceptance.yml` | Explicit live testing of a reviewed SHA against a disposable test deployment |
| Provider `scripts/verify-registry-release` | Check Registry ingestion/docs/latest, then install and load the released provider |
| Terraform Registry | Existing GitHub integration, version metadata, download metadata and versioned documentation |

## Snapshot updates

Mono owns the API contract and checks that its committed postprocessed OpenAPI
files match generation. Adopt a newer snapshot in an ordinary provider PR when
a feature or fix needs it. Copy both public specs from one selected mono commit,
record that commit, source paths and SHA-256 hashes in `spec/provenance.json`, and run
`./scripts/generate` followed by `./scripts/generate --check`. Commit the inputs
and generated output together.

New API endpoints do not automatically become Terraform resources. Resource
exposure and behavior remain configured in `terraform.yaml`; API changes can
require catalog or compatibility mapping edits before generation succeeds.

Runtime, catalog and generator fixes can release with the current pinned specs.
Release preparation does not fetch mono or refresh snapshots. The shared Go
client covers APIs beyond the Terraform catalog, so an unrelated endpoint can
change generated client files without changing Terraform schemas. Conversely,
an unchanged Terraform schema does not prove that client serialization or runtime
behavior is unaffected. Review the relevant client and behavior changes before
classifying an update as maintenance only.

## Release preparation and versions

Run **Actions → Prepare Release → Run workflow**, selecting `main`, when merged
provider changes are ready for a release proposal. Release Please updates one
`release-please--branches--main` PR with the proposed stable version and changelog.
Preparation has no scheduled or push trigger and does not publish a release.
Rerun it to incorporate subsequent merged changes into the candidate.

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

Non-breaking `chore` commits are hidden from the changelog and do not independently
qualify for a release proposal. Use that classification for confirmed maintenance,
including spec refreshes with no provider behavior change. Classify actual fixes
as `fix`, additions as `feat`, and breaking changes with `!` or `BREAKING CHANGE`;
then confirm the proposed version in the release PR. Maintenance changes already
on main remain included in the next released commit.

Release Please uses `GITHUB_TOKEN`, whose generated PRs do not trigger ordinary
PR workflows. Prepare Release therefore explicitly validates the PR's exact head
and posts the `release-candidate` commit status. After intentional merge, Release
Merged PR validates the exact merge SHA again and directly calls the reusable
publisher. It does not rely on a token-created tag triggering another workflow.

## Tests and what they establish

| Stage | Existing checks reused / new checks | Evidence |
| --- | --- | --- |
| Mono API PR | Existing OpenAPI generation drift check | Committed public contract matches generation |
| Snapshot adoption | Existing snapshot hash verification and `scripts/generate --check` | Pinned inputs match their provenance and regenerate the committed output |
| Provider PR and candidate | Existing generated-output checks, client/catalog/runtime/codec tests, provider build and example validation | Deterministic generation and internal behavior |
| Candidate Terraform tests | Existing real Terraform CLI tests against local HTTP fixtures | CRUD, import, drift, unknown/null/empty values, state handling and lookup behavior |
| Live acceptance | Existing opt-in lifecycle and linked-role suites, now exposed through a manual workflow | Selected behavior against the configured backend and credentials |
| Before publication | Existing GoReleaser packaging/signing, plus draft artifact verification | Complete signed packages exist before the release is public |
| After publication | New Registry poll and clean direct-install smoke test | Customers can resolve/install this version and Terraform can load its schemas |

The acceptance wrapper fails if no selected tests run or if a selected test skips.
Ordinary CI requires no Serval credentials. Live acceptance is separate: fixture
tests and a source SHA do not prove that required APIs are deployed. Run the live
suite for a release that depends on changed backend behavior and attach its exact
SHA/run evidence to the release PR. Live acceptance is a separate manual workflow,
not an automatic publication dependency.

The live suites create and delete test objects. They deliberately accept only
explicit disposable test-deployment URLs, not production. They do not establish
full Okta synchronization or external AWS provisioning. See the existing
[acceptance guide](../internal/acceptance/README.md) for coverage and fixtures.

## Activation

1. Land the provider workflows and allow provider GitHub Actions to create pull
   requests. Keep release PRs under maintainer review and inspect their
   `release-candidate` status before merging.
   Do not make that status a globally required main-branch check: ordinary PRs
   do not receive it. The publication workflow itself always requires validation
   of the exact merge commit, independent of branch-protection settings.
2. Preserve the existing Registry integration and signing secrets:
   `SERVAL_GPG_SIGNING_KEY` and `SERVAL_GPG_SIGNING_PASSWORD` (existing
   `GPG_SIGNING_KEY` / `GPG_SIGNING_PASSWORD` fallbacks remain supported).
3. Dispatch Prepare Release on `main` and inspect the proposed version, changelog
   and `release-candidate` checks. Leave the release PR unmerged until ready to
   publish. Confirm Registry ingestion and installation checks after publication.
4. For live tests, configure `TERRAFORM_ACCEPTANCE_RUNNER` as JSON labels including
   `self-hosted` and `linux` for a trusted runner with test-deployment network
   access. Restrict the `terraform-provider-acceptance` environment to the trusted
   main workflow and require approval of the reviewed candidate SHA. Store its
   fixture values as `SERVAL_TEST_*` environment variables and credentials as
   environment secrets, matching the acceptance guide. The workflow fails early
   if the runner configuration is absent.

No cross-repository GitHub App or mono sync environment is needed for this release
process. Live testing requires its separately configured runner, environment and
fixtures. Repository rules should restrict release tags and release workflow
changes to maintainers and enforce any required approving reviews.

The existing manual `v*` tag entry point also invokes the publisher and its checks
without a release PR. These tags must point to commits containing this pipeline.
GitHub runs the workflow from the tagged commit; tagging an older historical
commit can run its older, ungated workflow. Code in main cannot retroactively
change that behavior.

## Recovery and verification

Before publication, a failed check leaves no public release. A failed build or
upload can leave a tag and draft; rerun the failed workflow or dispatch Release
Merged PR with the same merged release PR number. The tag must still point to the
same SHA. Never move it to a new candidate.

After publication, Registry verification can still fail or time out. The release
is already public in that case. Inspect the Registry webhook/ingestion status and
rerun verification; do not replace the published assets. A publisher retry reruns
candidate checks, recognizes an existing public release, and verifies its Registry
installation without replacing its assets. Fixes to a published provider require
a new version.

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
