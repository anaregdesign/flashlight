import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from prometheus_report import report
from summarize_workloads import admission_rows


class PrometheusReportTest(unittest.TestCase):
    def run_report(self, counter, process_start=(), error=None):
        labels = {"job": "flashlight", "instance": "flashlight:8080"}

        def series(name, values, **extra_labels):
            return {"metric": dict(labels, __name__=name, **extra_labels),
                    "values": [[stamp, str(value)] for stamp, value in values]}

        timeline = [
            series("up", [(10, 1), (11, 1), (12, 1), (13, 1)]),
            series("go_memstats_alloc_bytes_total", counter),
            series("flashlight_rpc_admission_capacity", [(10, 8), (13, 8)], pool="unary"),
            series("flashlight_rpc_admission_capacity", [(10, 8), (13, 8)], pool="watch"),
            series("flashlight_rpc_admission_in_flight", [(10, 0), (11, 8), (13, 0)], pool="unary"),
            series("flashlight_rpc_admission_in_flight", [(10, 0), (11, 3), (13, 0)], pool="watch"),
            series("flashlight_rpc_admission_rejections_total", [(10, 4), (13, 9)], pool="unary", reason="overloaded"),
            series("flashlight_rpc_admission_rejections_total", [(10, 3), (13, 4)], pool="watch", reason="body_limit"),
            # A new status label has no baseline sample at the first scrape.
            series("flashlight_rpc_requests_total", [(12, 3), (13, 4)], method="Get", code="unavailable"),
        ]
        if process_start:
            timeline.append(series("process_start_time_seconds", process_start))

        with tempfile.TemporaryDirectory() as work:
            output = Path(work)
            for name, stamp in (("before", 10), ("after", 13)):
                snapshot = {"scrape_unix_seconds": str(stamp), "data": [
                    {"metric": item["metric"], "value": sample}
                    for item in timeline for sample in item["values"] if sample[0] == stamp
                ]}
                (output / f"prometheus-{name}.json").write_text(json.dumps(snapshot))
            with patch("prometheus_report.query", return_value=timeline):
                if error:
                    with self.assertRaisesRegex(RuntimeError, error):
                        report("http://prometheus", output)
                else:
                    report("http://prometheus", output)
            return json.loads((output / "prometheus.json").read_text())

    def test_mid_run_counter_drop_with_positive_net_change(self):
        result = self.run_report([(10, 100), (11, 3), (12, 90), (13, 101)], error="counter reset")
        drop, = result["discontinuities"]
        self.assertEqual((drop["metric"], drop["before"], drop["after"]), ("go_memstats_alloc_bytes_total", [10, 100], [11, 3]))

    def test_process_restart_without_counter_drop(self):
        result = self.run_report(
            [(10, 100), (11, 110), (12, 120), (13, 130)],
            [(10, 1), (11, 1), (12, 11), (13, 11)],
            error="process restarted",
        )
        restart, = result["discontinuities"]
        self.assertEqual((restart["metric"], restart["before"], restart["after"]), ("process_start_time_seconds", [11, 1], [12, 11]))

    def test_new_series_accepted_and_out_of_window_samples_ignored(self):
        result = self.run_report(
            [(9, 500), (10, 100), (11, 110), (12, 120), (13, 130)],
            [(10, 1), (11, 1), (12, 1), (13, 1)],
        )
        self.assertEqual(result["discontinuities"], [])
        new_series = next(item for item in result["counters"] if item["labels"].get("code") == "unavailable")
        self.assertEqual(new_series["delta"], 4)

    def test_admission_slots_and_rejections_by_pool(self):
        result = self.run_report([(10, 0), (13, 1)])
        self.assertIn("flashlight_rpc_admission_capacity", result["timeline_query"])
        self.assertEqual(list(admission_rows("sample", result)), [
            ("sample", "unary", "8", "8", "5", "0", "0"),
            ("sample", "watch", "8", "3", "0", "1", "0"),
        ])
