import json
from pathlib import Path
import tempfile
import unittest

from summarize_workloads import PAIR_SETTINGS, paired_rows, read_settings


class CaptureProvenanceTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.path = Path(scratch.name)
        self.case = {"arguments": ["point-mixed", "-workers", "16"], "image": "sha256:image",
                     "revision": "a" * 40, "profile": "point-mixed", "repeat": 1, "variant": "baseline"}
        self.settings = {"metadata_version": "3", "hitch_mode": "direct", "backend": "hitch-sdk", "runner_tree": "clean", "client_modified": "false",
                         "client_revision": "b" * 40, "server_image": self.case["image"],
                         "server_revision": self.case["revision"],
                         "workload_arguments": json.dumps(self.case["arguments"])}
        for file in ("complete", "workload.json", "prometheus.json"):
            (self.path / file).touch()
        self.write_settings()

    def write_settings(self):
        (self.path / "environment.txt").write_text(
            "\n".join(f"{key}={value}" for key, value in self.settings.items()) + "\n", encoding="utf-8")

    def test_partial_run_with_reports_cannot_be_compared(self):
        (self.path / "complete").unlink()
        with self.assertRaisesRegex(ValueError, "did not complete"):
            read_settings(self.path, self.case)

    def test_matrix_requires_matching_source_and_arguments(self):
        self.assertEqual(read_settings(self.path, self.case)["server_revision"], self.case["revision"])
        for key, value, error in (
            ("server_revision", "c" * 40, "different Server revision"),
            ("workload_arguments", '["point-mixed", "-workers", "1"]', "different workload arguments"),
            ("client_modified", "true", "requires clean"),
            ("client_revision", "unknown", "requires clean"),
        ):
            with self.subTest(key=key):
                original = self.settings[key]
                self.settings[key] = value
                self.write_settings()
                with self.assertRaisesRegex(ValueError, error):
                    read_settings(self.path, self.case)
                self.settings[key] = original

    def test_pairs_require_recorded_matching_environment(self):
        settings = {key: key for key in PAIR_SETTINGS} | self.settings
        operation = {"successful_operations_per_second": 100, "latency_seconds": {"p95": 0.02}}
        candidate = dict(self.case, variant="candidate")
        base = (self.case, {"get": operation}, settings)
        match = (candidate, {"get": operation}, settings.copy())
        self.assertEqual(list(paired_rows([base, match])), [("point-mixed", 1, "get", "0.00", "0.00")])
        for key, value in (("docker_environment", "other engine"), ("volume_driver", ""),
                           ("client_sha256", "other binary"), ("hitch_splits", "other topology"),
                           ("hitch_mode", "gateway"), ("hitch_gateway_image_ref", "another digest"),
                           ("hitch_gateway_image", "another Gateway image"),
                           ("hitch_gateway_cpus", "3"), ("hitch_images", "another Store image"), ("indexes", "another catalog")):
            with self.subTest(key=key):
                mismatch = (candidate, match[1], dict(settings, **{key: value}))
                with self.assertRaisesRegex(ValueError, key):
                    list(paired_rows([base, mismatch]))

    def test_rejects_incompatible_capture(self):
        self.settings["metadata_version"] = "2"
        self.write_settings()
        with self.assertRaisesRegex(ValueError, "different capture format"):
            read_settings(self.path, None)


if __name__ == "__main__":
    unittest.main()
