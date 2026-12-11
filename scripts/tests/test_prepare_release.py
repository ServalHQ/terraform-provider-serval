import json
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


HELPER = Path(__file__).resolve().parents[1] / "prepare-release"
METADATA = (".release-please-manifest.json", "version.txt", "internal/version.go", "CHANGELOG.md")


class PrepareReleaseTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        directory = Path(self.temporary.name)
        self.root = directory / "provider"
        self.root.mkdir()
        (self.root / "scripts").mkdir()
        shutil.copy2(HELPER, self.root / "scripts/prepare-release")
        (self.root / "internal").mkdir()
        self.notes = directory / "release notes.md"
        self.notes.write_text("### Features\n\n- Add the successor provider.\n")
        self.git("init", "-b", "main")
        self.git("config", "user.name", "Release test")
        self.git("config", "user.email", "release-test@example.invalid")
        self.git("config", "commit.gpgsign", "false")
        self.git("config", "core.hooksPath", "/dev/null")
        self.write_metadata("0.26.0")
        self.commit()
        self.git("checkout", "-b", "release/v1.0.0")

    def git(self, *arguments):
        return subprocess.check_output(["git", "-C", str(self.root), *arguments], text=True, stderr=subprocess.DEVNULL).strip()

    def write_metadata(self, version):
        (self.root / METADATA[0]).write_text(json.dumps({".": version}, indent=2))
        (self.root / METADATA[1]).write_text(version + "\n")
        (self.root / METADATA[2]).write_text(f'package internal\n\nconst PackageVersion = "{version}" // x-release-please-version\n')
        (self.root / METADATA[3]).write_text(f"# Changelog\n\n## {version} (2026-03-26)\n\n- Previous release.\n")

    def commit(self):
        self.git("add", ".")
        self.git("commit", "-m", "Fixture state")
        self.git("update-ref", "refs/remotes/origin/main", "HEAD")

    def run_prepare(self, version="1.0.0"):
        return subprocess.run([str(self.root / "scripts/prepare-release"), version, "--notes", str(self.notes)],
                              capture_output=True, text=True, cwd=self.root)

    def snapshot(self):
        return {name: (self.root / name).read_bytes() for name in METADATA}

    def assert_refused_without_changes(self, version="1.0.0"):
        before = self.snapshot()
        refs = self.git("show-ref")
        result = self.run_prepare(version)
        self.assertNotEqual(result.returncode, 0, result.stdout)
        self.assertEqual(self.snapshot(), before)
        self.assertEqual(self.git("show-ref"), refs)
        return result

    def test_first_stable_prepares_only_version_files_and_preserves_history(self):
        history = (self.root / "CHANGELOG.md").read_text().split("\n", 1)[1].lstrip("\n")
        refs = self.git("show-ref")
        result = self.run_prepare()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads((self.root / METADATA[0]).read_text()), {".": "1.0.0"})
        self.assertEqual((self.root / METADATA[1]).read_text(), "1.0.0\n")
        self.assertIn('const PackageVersion = "1.0.0" // x-release-please-version', (self.root / METADATA[2]).read_text())
        changelog = (self.root / "CHANGELOG.md").read_text()
        self.assertRegex(changelog, r"\A# Changelog\n\n## 1\.0\.0 \(\d{4}-\d{2}-\d{2}\)")
        self.assertIn(self.notes.read_text().strip(), changelog)
        self.assertTrue(changelog.endswith(history))
        self.assertEqual(set(self.git("diff", "--name-only").splitlines()), set(METADATA))
        self.assertEqual(self.git("show-ref"), refs)
        self.assertIn('--head release/v1.0.0 --title "release: 1.0.0"', result.stdout)
        self.assertIn(f"--body-file '{self.notes.resolve()}'", result.stdout)

    def test_subsequent_release_uses_explicit_version(self):
        self.write_metadata("1.0.0")
        self.commit()
        self.git("checkout", "-b", "release/v1.1.0")
        result = self.run_prepare("1.1.0")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(json.loads((self.root / METADATA[0]).read_text())["."], "1.1.0")

    def test_rejects_invalid_and_nonincreasing_versions(self):
        for version in ["v1.0.0", "1.0.0-rc.1", "01.0.0", "1.0", "1.0.0+build", "0.26.0", "0.25.0"]:
            with self.subTest(version=version):
                if version in ["0.26.0", "0.25.0"]:
                    self.git("checkout", "-B", f"release/v{version}")
                self.assert_refused_without_changes(version)

    def test_rejects_wrong_branch_or_detached_head(self):
        self.git("checkout", "main")
        self.assert_refused_without_changes()
        self.git("checkout", "--detach")
        self.assert_refused_without_changes()

    def test_rejects_release_branch_that_differs_from_origin_main(self):
        (self.root / "another-file").write_text("unreviewed change\n")
        self.git("add", ".")
        self.git("commit", "-m", "Extra change")
        self.assert_refused_without_changes()

    def test_rejects_staged_unstaged_and_untracked_changes(self):
        path = self.root / "version.txt"
        path.write_text("0.26.0\n\n")
        self.assert_refused_without_changes()
        self.git("add", "version.txt")
        self.assert_refused_without_changes()
        self.git("reset", "--hard", "HEAD")
        (self.root / "untracked").write_text("unrelated work")
        self.assert_refused_without_changes()

    def test_rejects_inconsistent_version_metadata(self):
        for path, content in [("version.txt", "0.25.0\n"), ("internal/version.go", 'package internal\nconst PackageVersion = "0.25.0"\n')]:
            with self.subTest(path=path):
                self.write_metadata("0.26.0")
                (self.root / path).write_text(content)
                self.commit()
                self.assert_refused_without_changes()

    def test_rejects_existing_tag(self):
        self.git("tag", "v1.0.0")
        self.assert_refused_without_changes()

    def test_rejects_existing_changelog_version(self):
        path = self.root / "CHANGELOG.md"
        path.write_text(path.read_text() + "\n## [1.0.0](https://example.invalid) (2026-12-10)\n\n- Already recorded.\n")
        self.commit()
        self.assert_refused_without_changes()

    def test_rejects_empty_notes_or_extra_version_headings(self):
        for notes in ["", " \n", "# Release\nNotes", "## 1.0.0\nNotes", "  ## Another version\nNotes"]:
            with self.subTest(notes=notes):
                self.notes.write_text(notes)
                self.assert_refused_without_changes()

    def test_missing_notes_leave_metadata_untouched(self):
        self.notes.unlink()
        self.assert_refused_without_changes()


if __name__ == "__main__":
    unittest.main()
