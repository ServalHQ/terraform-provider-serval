const fs = require('node:fs');
const {createHash} = require('node:crypto');

const stableVersion = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/;
const tagPattern = /^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-[0-9A-Za-z]+(?:[.-][0-9A-Za-z]+)*)?$/;
const releaseBranch = 'release-please--branches--main';

function candidate(pr, repository, manifest) {
  if (!pr.merged || pr.base.ref !== 'main' || pr.head.repo?.full_name !== repository ||
      pr.head.ref !== releaseBranch || pr.merged_by?.type !== 'User' || pr.auto_merge) {
    throw new Error('Publication requires an intentionally merged, same-repository release PR on main.');
  }
  const version = manifest['.'];
  if (!stableVersion.test(version) || pr.title !== `release: ${version}`) {
    throw new Error('Release PR title and stable manifest version must agree.');
  }
  if (!/^[a-f0-9]{40}$/.test(pr.merge_commit_sha)) throw new Error('Missing exact merge SHA.');
  return {sha: pr.merge_commit_sha, tag: `v${version}`};
}

function notesForVersion(changelog, version) {
  const sections = changelog.split(/(?=^## )/m);
  const section = sections.find(section => {
    const match = section.match(/^## (?:\[([^\]]+)\]|([^\s]+))/);
    return (match?.[1] || match?.[2]) === version;
  });
  if (!section || !section.trim().includes('\n')) throw new Error(`Missing reviewed changelog for ${version}.`);
  return section.trim();
}

async function optional(request) {
  try { return (await request()).data; } catch (error) {
    if (error.status !== 404) throw error;
    return undefined;
  }
}

async function tagSHA(github, repo, tag) {
  let ref = await optional(() => github.rest.git.getRef({...repo, ref: `tags/${tag}`}));
  if (!ref) return undefined;
  let object = ref.object;
  while (object.type === 'tag') object = (await github.rest.git.getTag({...repo, tag_sha: object.sha})).data.object;
  if (object.type !== 'commit') throw new Error('Release tag must reference a commit.');
  return object.sha;
}

async function prepare({github, context, core}) {
  const repo = context.repo;
  const tag = process.env.RELEASE_TAG;
  const sha = process.env.RELEASE_SHA;
  if (!tagPattern.test(tag) || !/^[a-f0-9]{40}$/.test(sha)) throw new Error('Invalid release tag or SHA.');
  const existingSHA = await tagSHA(github, repo, tag);
  if (existingSHA && existingSHA !== sha) throw new Error('Existing tag points to a different commit; never move it.');
  const version = tag.slice(1);
  const releases = await github.paginate(github.rest.repos.listReleases, {...repo, per_page: 100});
  const matching = releases.filter(release => release.tag_name === tag);
  if (matching.length > 1) throw new Error('Multiple releases have the candidate tag.');
  let release = matching[0];
  const newerStable = releases.some(r => !r.draft && !r.prerelease && stableVersion.test(r.tag_name.slice(1)) &&
    compareStable(r.tag_name.slice(1), version) > 0);
  core.setOutput('expect_latest', String(stableVersion.test(version) && !newerStable));
  if (release && !release.draft) {
    if (existingSHA !== sha) throw new Error('Published release has no matching tag.');
    core.setOutput('release_id', releaseID(release.id));
    core.setOutput('published', 'true');
    return;
  }
  if (release && release.target_commitish !== sha) throw new Error('Draft release targets a different commit.');
  let body;
  if (!release) {
    if (stableVersion.test(version)) body = notesForVersion(fs.readFileSync('CHANGELOG.md', 'utf8'), version);
    else body = (await github.rest.repos.generateReleaseNotes({...repo, tag_name: tag, target_commitish: sha})).data.body;
    body += `\n\nSource commit: ${sha}\n`;
  }
  if (!existingSHA) await github.rest.git.createRef({...repo, ref: `refs/tags/${tag}`, sha});
  if (!release) release = (await github.rest.repos.createRelease({...repo, tag_name: tag, target_commitish: sha,
    name: tag, body, draft: true, prerelease: !stableVersion.test(version), make_latest: 'false'})).data;
  const id = releaseID(release.id);
  assertDraft(release, id, tag, sha);
  core.setOutput('release_id', id);
  core.setOutput('published', 'false');
}

function releaseID(value) {
  if (!/^[1-9]\d*$/.test(String(value)) || !Number.isSafeInteger(Number(value))) throw new Error('Invalid release ID.');
  return Number(value);
}

function assertDraft(release, id, tag, sha) {
  if (release.id !== id || release.draft !== true || release.tag_name !== tag || release.target_commitish !== sha) {
    throw new Error('Expected the exact candidate draft ID, tag and SHA.');
  }
}

function compareStable(left, right) {
  const a = left.split('.').map(Number);
  const b = right.split('.').map(Number);
  for (let i = 0; i < 3; i++) if (a[i] !== b[i]) return a[i] - b[i];
  return 0;
}

async function publish({github, context}) {
  const repo = context.repo;
  const tag = process.env.RELEASE_TAG;
  const sha = process.env.RELEASE_SHA;
  const id = releaseID(process.env.RELEASE_ID);
  if (await tagSHA(github, repo, tag) !== sha) throw new Error('Tag changed during the build.');
  const release = (await github.rest.repos.getRelease({...repo, release_id: id})).data;
  assertDraft(release, id, tag, sha);
  const prefix = `terraform-provider-serval_${tag.slice(1)}`;
  const sums = fs.readFileSync(`dist/${prefix}_SHA256SUMS`, 'utf8').trim().split('\n');
  const expected = sums.map(line => {
    const match = line.match(/^[a-f0-9]{64}\s+\*?(\S+)$/);
    if (!match) throw new Error('Invalid checksum entry.');
    return match[1];
  });
  expected.push(`${prefix}_SHA256SUMS`, `${prefix}_SHA256SUMS.sig`);
  if (!expected.includes(`${prefix}_manifest.json`) || !expected.some(name => name.endsWith('_linux_amd64.zip')) ||
      !expected.some(name => name.endsWith('_darwin_arm64.zip'))) throw new Error('Missing required provider artifacts.');
  const assets = await github.paginate(github.rest.repos.listReleaseAssets, {...repo, release_id: release.id, per_page: 100});
  if (expected.some(name => !assets.some(asset => asset.name === name && asset.state === 'uploaded' && asset.size > 0))) {
    throw new Error('Draft release is missing uploaded artifacts.');
  }
  for (const name of expected) {
    const path = name === `${prefix}_manifest.json` ? 'terraform-registry-manifest.json' : `dist/${name}`;
    const digest = `sha256:${createHash('sha256').update(fs.readFileSync(path)).digest('hex')}`;
    if (assets.find(asset => asset.name === name).digest !== digest) throw new Error(`Uploaded artifact digest differs: ${name}`);
  }
  await github.rest.repos.updateRelease({...repo, release_id: release.id, draft: false,
    prerelease: !stableVersion.test(tag.slice(1)), make_latest: process.env.EXPECT_LATEST === 'true' ? 'true' : 'false'});
}

async function markPublished({github, context, core}) {
  const repo = context.repo;
  const tag = process.env.RELEASE_TAG;
  const sha = process.env.RELEASE_SHA;
  const issue_number = Number(process.env.RELEASE_PR);
  if (!tagPattern.test(tag) || !/^[a-f0-9]{40}$/.test(sha) || !Number.isSafeInteger(issue_number) || issue_number < 1) {
    throw new Error('Invalid release candidate for label reconciliation.');
  }
  const release = await optional(() => github.rest.repos.getReleaseByTag({...repo, tag}));
  if (!release || release.draft !== false || !release.published_at) {
    core.info('The candidate is not publicly released; leaving release PR labels unchanged.');
    return;
  }
  if (release.tag_name !== tag || release.target_commitish !== sha || await tagSHA(github, repo, tag) !== sha) {
    throw new Error('Public release does not match the candidate tag and SHA; leaving labels unchanged.');
  }
  await github.rest.issues.addLabels({...repo, issue_number, labels: ['autorelease: tagged', 'autorelease: published']});
  try { await github.rest.issues.removeLabel({...repo, issue_number, name: 'autorelease: pending'}); }
  catch (error) { if (error.status !== 404) throw error; }
  if (process.env.PUBLISH_RESULT !== 'success') {
    core.warning('GitHub publication succeeded, so the release PR is no longer pending. The failed publication or Registry verification jobs still require investigation.');
  }
}

module.exports = {candidate, notesForVersion, prepare, publish, markPublished, releaseBranch, stableVersion, tagPattern, tagSHA, compareStable};
