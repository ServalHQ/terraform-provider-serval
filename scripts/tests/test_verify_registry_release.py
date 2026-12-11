import importlib.machinery
import importlib.util
import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock


loader = importlib.machinery.SourceFileLoader("verify_registry_release", str(Path(__file__).parents[1] / "verify-registry-release"))
specification = importlib.util.spec_from_loader(loader.name, loader)
verify = importlib.util.module_from_spec(specification)
loader.exec_module(verify)


class RegistryVerificationTests(unittest.TestCase):
    def test_ingested_version_without_documentation_is_not_ready(self):
        fetch = mock.Mock(return_value={"version": "1.0.0", "docs": []})
        ready, reason = verify.registry_ready("1.0.0", False, fetch)
        self.assertFalse(ready)
        self.assertIn("documentation", reason)

    def test_stable_release_waits_for_registry_latest(self):
        metadata = {"version": "1.0.0", "docs": [{"category": "overview"}, {"category": "resources"}]}
        fetch = mock.Mock(side_effect=[metadata, {"data": {"attributes": {"version": "0.26.0"}}}])
        ready, reason = verify.registry_ready("1.0.0", True, fetch)
        self.assertFalse(ready)
        self.assertIn("0.26.0", reason)

    def test_rc_install_does_not_require_latest(self):
        metadata = {"version": "1.0.0-rc.1", "docs": [{"category": "overview"}, {"category": "resources"}]}
        fetch = mock.Mock(return_value=metadata)
        self.assertTrue(verify.registry_ready("1.0.0-rc.1", False, fetch)[0])
        fetch.assert_called_once()

    def test_schema_requires_expected_provider(self):
        with self.assertRaisesRegex(RuntimeError, "Serval"):
            verify.verify_schema({"provider_schemas": {"registry.terraform.io/hashicorp/null": {}}})
        self.assertEqual((1, 1), verify.verify_schema({"provider_schemas": {verify.SOURCE: {
            "resource_schemas": {"serval_workspace": {}}, "data_source_schemas": {"serval_user": {}}
        }}}))

    def test_local_overrides_and_provider_credentials_do_not_affect_installation(self):
        with tempfile.TemporaryDirectory() as temporary, mock.patch.dict(os.environ, {
            "TF_CLI_ARGS_init": "-plugin-dir=/bad", "TF_REATTACH_PROVIDERS": "{}",
            "TF_PLUGIN_CACHE_DIR": "/bad", "TF_DATA_DIR": "/bad", "SERVAL_CLIENT_SECRET": "secret",
        }):
            environment = verify.isolated_environment(Path(temporary))
            for key in ["TF_CLI_ARGS_init", "TF_REATTACH_PROVIDERS", "TF_PLUGIN_CACHE_DIR", "TF_DATA_DIR", "SERVAL_CLIENT_SECRET"]:
                self.assertNotIn(key, environment)
            self.assertIn("direct {}", Path(environment["TF_CLI_CONFIG_FILE"]).read_text())

    def test_ingestion_timeout_is_an_error(self):
        with mock.patch.object(verify, "registry_ready", return_value=(False, "missing docs")):
            with self.assertRaisesRegex(RuntimeError, "missing docs"):
                verify.wait_for_registry("1.0.0", True, 0, 1)


if __name__ == "__main__":
    unittest.main()
