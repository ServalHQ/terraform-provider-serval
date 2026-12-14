import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest


RUNNER = Path(__file__).resolve().parents[1] / "test-acceptance"


class AcceptanceRunnerTests(unittest.TestCase):
    def run_suite(self, events, exit_code=0, suite="fixtures"):
        with tempfile.TemporaryDirectory() as directory:
            fake_go = Path(directory) / "go"
            fake_go.write_text(
                "#!/usr/bin/env python3\n"
                "import os, sys\n"
                "print(os.environ['TEST_GO_EVENTS'])\n"
                "sys.exit(int(os.environ['TEST_GO_EXIT']))\n"
            )
            fake_go.chmod(0o755)
            env = os.environ.copy()
            env.update(
                PATH=f"{directory}{os.pathsep}{env['PATH']}",
                TEST_GO_EVENTS="\n".join(json.dumps(event) for event in events),
                TEST_GO_EXIT=str(exit_code),
            )
            return subprocess.run(
                [str(RUNNER), suite], env=env, capture_output=True, text=True
            )

    def test_successful_execution(self):
        result = self.run_suite([
            {"Action": "run", "Test": "TestTerraformLifecycle"},
            {"Action": "pass", "Test": "TestTerraformLifecycle"},
        ])
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("1 acceptance tests executed without skips", result.stdout)

    def test_empty_selection_is_not_a_pass(self):
        result = self.run_suite([{"Action": "pass", "Package": "acceptance"}])
        self.assertNotEqual(result.returncode, 0)

    def test_skipped_test_or_subtest_is_not_a_pass(self):
        for name in ["TestTerraformLifecycle", "TestTerraformLifecycle/create"]:
            with self.subTest(name=name):
                result = self.run_suite([
                    {"Action": "run", "Test": "TestTerraformLifecycle"},
                    {"Action": "skip", "Test": name},
                    {"Action": "pass", "Test": "TestTerraformLifecycle"},
                ])
                self.assertNotEqual(result.returncode, 0)

    def test_go_failure_is_not_masked_by_tee(self):
        result = self.run_suite([
            {"Action": "run", "Test": "TestTerraformLifecycle"},
            {"Action": "pass", "Test": "TestTerraformLifecycle"},
        ], exit_code=1)
        self.assertNotEqual(result.returncode, 0)

    def test_anchored_live_selection_rejects_skipped_subtest(self):
        result = self.run_suite([
            {"Action": "run", "Test": "TestAccLiveLifecycle"},
            {"Action": "skip", "Test": "TestAccLiveLifecycle/create"},
            {"Action": "pass", "Test": "TestAccLiveLifecycle"},
        ], suite="live")
        self.assertNotEqual(result.returncode, 0)

    def test_all_live_suites_must_execute(self):
        result = self.run_suite([
            {"Action": "run", "Test": "TestAccLiveLifecycle"},
            {"Action": "pass", "Test": "TestAccLiveLifecycle"},
            {"Action": "run", "Test": "TestAccLiveExternalIDLookupLinkedRole"},
            {"Action": "pass", "Test": "TestAccLiveExternalIDLookupLinkedRole"},
        ], suite="live-all")
        self.assertNotEqual(result.returncode, 0)

    def test_live_drafts_must_execute(self):
        result = self.run_suite([
            {"Action": "run", "Test": "TestAccLiveDraftLifecycle"},
            {"Action": "pass", "Test": "TestAccLiveDraftLifecycle"},
        ], suite="live-drafts")
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_live_activation_must_execute(self):
        result = self.run_suite([
            {"Action": "run", "Test": "TestAccLiveActivationLifecycle"},
            {"Action": "pass", "Test": "TestAccLiveActivationLifecycle"},
        ], suite="live-activation")
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_all_live_suites_includes_activation(self):
        events = []
        for name in ["TestAccLiveLifecycle", "TestAccLiveExternalIDLookupLinkedRole",
                     "TestAccLiveDraftLifecycle"]:
            events.extend([{"Action": "run", "Test": name}, {"Action": "pass", "Test": name}])
        self.assertNotEqual(self.run_suite(events, suite="live-all").returncode, 0)
        events.extend([
            {"Action": "run", "Test": "TestAccLiveActivationLifecycle"},
            {"Action": "pass", "Test": "TestAccLiveActivationLifecycle"},
        ])
        result = self.run_suite(events, suite="live-all")
        self.assertEqual(result.returncode, 0, result.stderr)


if __name__ == "__main__":
    unittest.main()
