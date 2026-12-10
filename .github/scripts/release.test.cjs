const assert = require('node:assert/strict');
const test = require('node:test');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {createHash} = require('node:crypto');
const {candidate, notesForVersion, prepare, publish, tagSHA, compareStable} = require('./release.cjs');

const sha = 'a'.repeat(40);
const pr = {merged: true, base: {ref: 'main'}, head: {ref: 'release-please--branches--main', repo: {full_name: 'ServalHQ/terraform-provider-serval'}},
  merged_by: {type: 'User'}, title: 'release: 1.0.0', merge_commit_sha: sha};

test('only a merged release PR with an agreeing stable version authorizes publication', () => {
  assert.deepEqual(candidate(pr, 'ServalHQ/terraform-provider-serval', {'.': '1.0.0'}), {sha, tag: 'v1.0.0'});
  for (const patch of [{merged: false}, {head: {...pr.head, ref: 'feature'}}, {merged_by: {type: 'Bot'}},
    {auto_merge: {}}, {base: {ref: 'other'}}, {title: 'release: 2.0.0'}, {merge_commit_sha: 'main'},
    {head: {...pr.head, repo: {full_name: 'someone/fork'}}}]) {
    assert.throws(() => candidate({...pr, ...patch}, 'ServalHQ/terraform-provider-serval', {'.': '1.0.0'}));
  }
  assert.throws(() => candidate({...pr, title: 'release: 1.0.0-rc.1'}, 'ServalHQ/terraform-provider-serval', {'.': '1.0.0-rc.1'}));
});

test('release notes contain only the reviewed version section', () => {
  const text = '# Changelog\n\n## [1.0.0](compare-url) (date)\n\n### Features\n- New API\n\n## 0.26.0 (date)\n- Old API\n';
  assert.equal(notesForVersion(text, '1.0.0'), '## [1.0.0](compare-url) (date)\n\n### Features\n- New API');
  assert.throws(() => notesForVersion(text, '1.1.0'));
});

test('annotated tags resolve to their commit', async () => {
  const github = {rest: {git: {getRef: async () => ({data: {object: {type: 'tag', sha: 'annotation'}}}),
    getTag: async () => ({data: {object: {type: 'commit', sha}}})}}};
  assert.equal(await tagSHA(github, {}, 'v1.0.0'), sha);
});

test('retrying an already published candidate does not mutate its release or assets', async () => {
  process.env.RELEASE_SHA = sha;
  process.env.RELEASE_TAG = 'v1.0.0';
  const outputs = {};
  const github = {paginate: async () => [], rest: {git: {getRef: async () => ({data: {object: {type: 'commit', sha}}})},
    repos: {getReleaseByTag: async () => ({data: {draft: false}})}}};
  await prepare({github, context: {repo: {}}, core: {setOutput: (k, v) => outputs[k] = v}});
  assert.equal(outputs.published, 'true');
  assert.equal(outputs.expect_latest, 'true');
  process.env.RELEASE_SHA = 'b'.repeat(40);
  await assert.rejects(prepare({github, context: {repo: {}}, core: {}}), /different commit/);
});

test('stable backports do not displace a newer latest release', () => {
  assert.ok(compareStable('1.10.0', '1.9.9') > 0);
  assert.ok(compareStable('1.0.1', '2.0.0') < 0);
  assert.equal(compareStable('1.0.0', '1.0.0'), 0);
});

test('an interrupted draft resumes without creating or moving a tag', async () => {
  process.env.RELEASE_SHA = sha;
  process.env.RELEASE_TAG = 'v1.0.0';
  const outputs = {};
  const github = {paginate: async () => [], rest: {git: {getRef: async () => ({data: {object: {type: 'commit', sha}}})},
    repos: {getReleaseByTag: async () => ({data: {draft: true, target_commitish: sha}})}}};
  await prepare({github, context: {repo: {}}, core: {setOutput: (k, v) => outputs[k] = v}});
  assert.equal(outputs.published, 'false');
  github.rest.repos.getReleaseByTag = async () => ({data: {draft: true, target_commitish: 'main'}});
  await assert.rejects(prepare({github, context: {repo: {}}, core: {setOutput() {}}}), /different commit/);
});

test('publication requires every checksum, signature and manifest asset with matching content', async () => {
  const original = process.cwd();
  const temporary = fs.mkdtempSync(path.join(os.tmpdir(), 'release-artifacts-'));
  process.env.RELEASE_SHA = sha;
  process.env.RELEASE_TAG = 'v1.0.0';
  process.env.EXPECT_LATEST = 'true';
  try {
    process.chdir(temporary);
    fs.mkdirSync('dist');
    const prefix = 'terraform-provider-serval_1.0.0';
    const files = {
      [`${prefix}_linux_amd64.zip`]: 'linux binary',
      [`${prefix}_darwin_arm64.zip`]: 'mac binary',
      [`${prefix}_manifest.json`]: '{"version":1,"metadata":{"protocol_versions":["6.0"]}}',
    };
    const digest = content => createHash('sha256').update(content).digest('hex');
    const checksums = Object.entries(files).map(([name, content]) => `${digest(content)}  ${name}`).join('\n');
    files[`${prefix}_SHA256SUMS`] = checksums;
    files[`${prefix}_SHA256SUMS.sig`] = 'verified separately by gpg';
    for (const [name, content] of Object.entries(files)) {
      fs.writeFileSync(name.endsWith('_manifest.json') ? 'terraform-registry-manifest.json' : `dist/${name}`, content);
    }
    let assets = Object.entries(files).map(([name, content]) => ({name, size: content.length, state: 'uploaded', digest: `sha256:${digest(content)}`}));
    const updates = [];
    const github = {paginate: async () => assets, rest: {
      git: {getRef: async () => ({data: {object: {type: 'commit', sha}}})},
      repos: {getReleaseByTag: async () => ({data: {id: 1, draft: true, target_commitish: sha}}),
        updateRelease: async update => updates.push(update)},
    }};
    const all = assets;
    assets = all.slice(0, -1);
    await assert.rejects(publish({github, context: {repo: {}}}), /missing uploaded artifacts/);
    assets = all.map((asset, i) => i === 0 ? {...asset, digest: 'sha256:wrong'} : asset);
    await assert.rejects(publish({github, context: {repo: {}}}), /digest differs/);
    assert.equal(updates.length, 0);
    assets = all;
    await publish({github, context: {repo: {}}});
    assert.deepEqual(updates, [{release_id: 1, draft: false, prerelease: false, make_latest: 'true'}]);
  } finally {
    process.chdir(original);
    fs.rmSync(temporary, {recursive: true, force: true});
  }
});
