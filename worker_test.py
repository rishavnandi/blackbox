import unittest
from unittest.mock import patch

import worker


class HuggingFaceURLTests(unittest.TestCase):
    def test_only_public_huggingface_resolve_urls_are_accepted(self):
        url = "https://huggingface.co/team/model/resolve/main/nested/model-q4.gguf"
        self.assertEqual(worker.validate_import_url(url), "nested/model-q4.gguf")

    def test_rejects_arbitrary_hosts_and_ambiguous_urls(self):
        for url in (
            "http://huggingface.co/team/model/resolve/main/model.gguf",
            "https://example.com/team/model/resolve/main/model.gguf",
            "https://huggingface.co/team/model/resolve/main/model.gguf?download=1",
            "https://huggingface.co/team/model/resolve/main/../model.gguf",
            "https://huggingface.co/team/model/resolve/main/model-00001-of-00004.gguf",
        ):
            with self.subTest(url=url), self.assertRaises(ValueError):
                worker.validate_import_url(url)

    def test_redirects_stay_on_huggingface_controlled_hosts(self):
        self.assertTrue(worker.safe_hf_url("https://cdn-lfs.hf.co/file"))
        self.assertFalse(worker.safe_hf_url("https://127.0.0.1/file"))
        self.assertFalse(worker.safe_hf_url("http://cdn-lfs.hf.co/file"))

    def test_model_revision_metadata_pins_and_bounds_file(self):
        commit = "a" * 40
        digest = "b" * 64
        metadata = {
            "sha": commit,
            "siblings": [{"rfilename": "nested/model-q4.gguf", "size": 1024, "lfs": {"size": 1024, "sha256": digest}}],
        }
        with patch.object(worker, "hf_json", return_value=metadata):
            url, size, sha256 = worker.pinned_file_metadata(
                "https://huggingface.co/team/model/resolve/main/nested/model-q4.gguf",
                "nested/model-q4.gguf",
            )
        self.assertEqual(url, f"https://huggingface.co/team/model/resolve/{commit}/nested/model-q4.gguf")
        self.assertEqual(size, 1024)
        self.assertEqual(sha256, digest)


class ModelSelectionTests(unittest.TestCase):
    def test_local_configured_model_is_first(self):
        with patch.object(worker, "ollama", "http://ollama:11434"), \
             patch.object(worker, "ollama_json", return_value={"models": [{"name": "imported:latest"}, {"name": "qwen:latest"}]}), \
             patch.dict(worker.os.environ, {"BLACKBOX_LOCAL_MODEL": "qwen:latest"}):
            self.assertEqual(worker.ollama_models(), ["qwen:latest", "imported:latest"])

    def test_provider_quota_can_be_detected_before_cli_timeout(self):
        self.assertIsInstance(worker.quota_error(b"Free usage limit reached."), worker.CloudQuotaError)
        self.assertIsInstance(worker.quota_error('{"type":"provider.free-limit","status":429}'), worker.CloudQuotaError)
        self.assertIsInstance(worker.quota_error("Too many requests"), worker.CloudQuotaError)
        self.assertIsNone(worker.quota_error(b"connection refused"))

    def test_cloud_models_discovers_all_v2_free_models_including_big_pickle(self):
        sample = "\n".join([
            "opencode/subq-savant-1.4-free",
            "opencode/big-pickle",
            "opencode/deepseek-v4.1-flash-free",
            "opencode/mimo-v2.6-flash-free",
            "other-provider/ignored-model",
        ])
        with patch.object(worker.subprocess, "check_output", return_value=sample) as mock_cmd:
            worker.model_cache = (0, [])
            models = worker.cloud_models(force=True)
        self.assertEqual(mock_cmd.call_args.args[0], ["opencode", "models", "--standalone"])
        self.assertEqual(
            models,
            [
                "opencode/mimo-v2.6-flash-free",
                "opencode/deepseek-v4.1-flash-free",
                "opencode/big-pickle",
                "opencode/subq-savant-1.4-free",
            ],
        )

    def test_opencode_config_uses_ask_permissions_for_free_tier_compatibility(self):
        import json
        cfg = json.loads(worker.os.environ["OPENCODE_CONFIG_CONTENT"])
        self.assertEqual(cfg.get("permissions"), [{"action": "*", "resource": "*", "effect": "ask"}])
        self.assertFalse(cfg.get("snapshots"))

    def test_opencode_updater_guards_hosts_and_versions(self):
        self.assertTrue(worker.safe_github_url("https://github.com/anomalyco/opencode/releases/download/v2.6.7/opencode-linux-arm64.tar.gz"))
        self.assertTrue(worker.safe_github_url("https://objects.githubusercontent.com/release/file.tar.gz"))
        self.assertFalse(worker.safe_github_url("http://github.com/file.tar.gz"))
        self.assertFalse(worker.safe_github_url("https://example.com/file.tar.gz"))
        self.assertLess(worker.parse_semver("2.6.7"), worker.parse_semver("v2.6.8"))
        self.assertEqual(worker.parse_semver("opencode v2.6.7"), (2, 6, 7))

    def test_cloud_model_requires_explicit_opt_in(self):
        catalog = {
            "models": ["local-model", "opencode/mimo-v2.6-flash-free"],
            "local_models": ["local-model"],
            "cloud_models": ["opencode/mimo-v2.6-flash-free"],
        }
        with patch.object(worker, "model_catalog", return_value=catalog):
            with self.assertRaises(worker.ConsentRequired):
                worker.answer({"question": "what happened", "model": "opencode/mimo-v2.6-flash-free"})

    def test_local_model_does_not_need_cloud_opt_in(self):
        catalog = {"models": ["local-model"], "local_models": ["local-model"], "cloud_models": []}
        response = {"choices": [{"message": {"content": "local answer"}}]}

        class LocalResponse:
            def __enter__(self):
                return self

            def __exit__(self, *_args):
                return False

            def read(self):
                import json
                return json.dumps(response).encode()

        with patch.object(worker, "model_catalog", return_value=catalog), \
             patch.object(worker, "local", "http://ollama:11434/v1"), \
             patch.object(worker, "urlopen", return_value=LocalResponse()):
            self.assertEqual(worker.answer({"question": "what happened", "model": "local-model"}), "local answer")


if __name__ == "__main__":
    unittest.main()
