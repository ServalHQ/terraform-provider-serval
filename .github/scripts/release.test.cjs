const assert = require('node:assert/strict');
const test = require('node:test');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {createHash} = require('node:crypto');
const {candidate, notesForVersion, validateVersionFiles, prepare, publish, tagSHA, compareStable} = require('./release.cjs');

const sha = 'a'.repeat(40);
const pr = {merged: true, base: {ref: 'main'}, head: {ref: 'release/v1.0.0', repo: {full_name: 'ServalHQ/terraform-provider-serval'}},
  merged_by: {type: 'User'}, title: 'release: 1.0.0', merge_commit_sha: sha};

test('only a merged release PR with an agreeing stable version authorizes publication', () => {
  assert.deepEqual(candidate(pr, 'ServalHQ/terraform-provider-serval', {'.': '1.0.0'}), {sha, tag: 'v1.0.0'});
  for (const patch of [{merged: false}, {head: {...pr.head, ref: 'feature'}}, {merged_by: {type: 'Bot'}},
    {head: {...pr.head, ref: 'release/v2.0.0'}}, {head: {...pr.head, ref: 'release-please--branches--main'}},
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
  assert.throws(() => notesForVersion(`${text}\n## 1.0.0\n- Duplicate\n`, '1.0.0'));
});

test('manual release metadata must agree across the tag, manifest, both version files and reviewed notes', () => {
  const original = process.cwd();
  const temporary = fs.mkdtempSync(path.join(os.tmpdir(), 'release-metadata-'));
  const files = {
    '.release-please-manifest.json': '{".":"1.0.0"}\n',
    'version.txt': '1.0.0\n',
    'internal/version.go': 'package internal\n\nconst PackageVersion = "1.0.0" // x-release-please-version\n',
    'CHANGELOG.md': '# Changelog\n\n## 1.0.0 (2026-12-10)\n\n- Reviewed release notes.\n',
  };
  try {
    process.chdir(temporary);
    fs.mkdirSync('internal');
    for (const [name, content] of Object.entries(files)) fs.writeFileSync(name, content);
    assert.equal(validateVersionFiles(), '1.0.0');
    assert.equal(validateVersionFiles('1.0.0'), '1.0.0');
    assert.throws(() => validateVersionFiles('1.0.1'), /must agree/);
    for (const [name, content] of Object.entries(files)) {
      fs.writeFileSync(name, content.replaceAll('1.0.0', '1.0.1'));
      assert.throws(() => validateVersionFiles('1.0.0'));
      fs.writeFileSync(name, content);
    }
    fs.writeFileSync('CHANGELOG.md', '# Changelog\n\n## 1.0.0\n\n');
    assert.throws(() => validateVersionFiles('1.0.0'), /reviewed changelog/);
    fs.writeFileSync('internal/version.go', `${files['internal/version.go']}const PackageVersion = "1.0.0"\n`);
    assert.throws(() => validateVersionFiles('1.0.0'), /must agree/);
  } finally {
    process.chdir(original);
    fs.rmSync(temporary, {recursive: true, force: true});
  }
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
  const github = {paginate: async () => [{id: 1, tag_name: 'v1.0.0', draft: false}],
    rest: {git: {getRef: async () => ({data: {object: {type: 'commit', sha}}})}, repos: {}}};
  await prepare({github, context: {repo: {}}, core: {setOutput: (k, v) => outputs[k] = v}});
  assert.equal(outputs.published, 'true');
  assert.equal(outputs.expect_latest, 'true');
  assert.equal(outputs.release_id, 1);
  process.env.RELEASE_SHA = 'b'.repeat(40);
  await assert.rejects(prepare({github, context: {repo: {}}, core: {}}), /different commit/);
});

test('stable backports do not displace a newer latest release', () => {
  assert.ok(compareStable('1.10.0', '1.9.9') > 0);
  assert.ok(compareStable('1.0.1', '2.0.0') < 0);
  assert.equal(compareStable('1.0.0', '1.0.0'), 0);
});

test('an interrupted draft resumes from paginated releases while the published tag endpoint returns 404', async () => {
  process.env.RELEASE_SHA = sha;
  process.env.RELEASE_TAG = 'v1.0.0';
  const outputs = {};
  let draft = {id: 42, tag_name: 'v1.0.0', draft: true, target_commitish: sha};
  let tagLookups = 0;
  const github = {paginate: async () => [...Array.from({length: 100}, (_, i) => ({tag_name: `v0.0.${i}`, draft: false})), draft],
    rest: {git: {getRef: async () => ({data: {object: {type: 'commit', sha}}})},
      repos: {getReleaseByTag: async () => { tagLookups++; throw Object.assign(new Error('Not Found'), {status: 404}); }}}};
  await prepare({github, context: {repo: {}}, core: {setOutput: (k, v) => outputs[k] = v}});
  assert.equal(outputs.published, 'false');
  assert.equal(outputs.release_id, 42);
  assert.equal(tagLookups, 0);
  draft = {...draft, target_commitish: 'main'};
  await assert.rejects(prepare({github, context: {repo: {}}, core: {setOutput() {}}}), /different commit/);
});

test('a newly created draft carries its returned ID into publication', async () => {
  process.env.RELEASE_SHA = sha;
  process.env.RELEASE_TAG = 'v1.0.0-rc.2';
  const outputs = {};
  const created = [];
  const github = {paginate: async () => [], rest: {
    git: {
      getRef: async () => { throw Object.assign(new Error('Not Found'), {status: 404}); },
      createRef: async ref => created.push(ref),
    },
    repos: {
      generateReleaseNotes: async () => ({data: {body: 'Release notes'}}),
      createRelease: async release => ({data: {...release, id: 84}}),
    },
  }};
  await prepare({github, context: {repo: {}}, core: {setOutput: (k, v) => outputs[k] = v}});
  assert.deepEqual(created, [{ref: 'refs/tags/v1.0.0-rc.2', sha}]);
  assert.equal(outputs.release_id, 84);
  assert.equal(outputs.published, 'false');
});

test('publication rejects a stale release ID, changed tag, changed SHA, or already published draft', async () => {
  process.env.RELEASE_SHA = sha;
  process.env.RELEASE_TAG = 'v1.0.0';
  process.env.RELEASE_ID = '42';
  const expected = {id: 42, draft: true, tag_name: 'v1.0.0', target_commitish: sha};
  for (const patch of [{id: 43}, {tag_name: 'v1.0.1'}, {target_commitish: 'b'.repeat(40)}, {draft: false}]) {
    const github = {rest: {
      git: {getRef: async () => ({data: {object: {type: 'commit', sha}}})},
      repos: {getRelease: async request => {
        assert.equal(request.release_id, 42);
        return {data: {...expected, ...patch}};
      }},
    }};
    await assert.rejects(publish({github, context: {repo: {}}}), /exact candidate draft ID, tag and SHA/);
  }
  const github = {rest: {
    git: {getRef: async () => ({data: {object: {type: 'commit', sha}}})},
    repos: {getRelease: async () => { throw Object.assign(new Error('Release was deleted'), {status: 404}); }},
  }};
  await assert.rejects(publish({github, context: {repo: {}}}), {status: 404});
});

test('publication requires every checksum, signature and manifest asset with matching content', async () => {
  const original = process.cwd();
  const temporary = fs.mkdtempSync(path.join(os.tmpdir(), 'release-artifacts-'));
  process.env.RELEASE_SHA = sha;
  process.env.RELEASE_TAG = 'v1.0.0';
  process.env.RELEASE_ID = '1';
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
      repos: {getRelease: async request => {
        assert.equal(request.release_id, 1);
        return {data: {id: 1, draft: true, tag_name: 'v1.0.0', target_commitish: sha}};
      },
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
