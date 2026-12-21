"""Export Flashlight metrics from the Prometheus HTTP API."""

import argparse
from decimal import Decimal
import json
import math
from pathlib import Path
import sys
import time
from urllib.parse import urlencode
from urllib.request import ProxyHandler, build_opener


JOB = '{job="flashlight"}'
# Keep the original sample timestamp by applying timestamp before filtering.
SUCCESSFUL_SCRAPE = f'timestamp(up{JOB}) and (up{JOB} == 1)'
OPENER = build_opener(ProxyHandler({}))
IN_FLIGHT = {"flashlight_http_document_in_flight", "flashlight_rpc_in_flight", "flashlight_rpc_admission_in_flight"}
ONE_MILLISECOND = Decimal("0.001")
PROCESS_START = "process_start_time_seconds"


def query(url, expression, at=None):
    params = {"query": expression}
    if at is not None:
        params["time"] = at
    with OPENER.open(f"{url}/api/v1/query?{urlencode(params)}", timeout=5) as response:
        result = json.load(response)
    if result["status"] != "success":
        raise RuntimeError(result["error"])
    return result["data"]["result"]


def write_json(path, data):
    staging = path.with_suffix(path.suffix + ".tmp")
    staging.write_text(json.dumps(data, indent=2, allow_nan=False) + "\n", encoding="utf-8")
    staging.replace(path)


def latest_successful_scrape(url):
    result = query(url, SUCCESSFUL_SCRAPE)
    return result[0]["value"][1] if result else "0"


def evaluation_time(scrape):
    # Prometheus accepts decimal seconds and can round the input down when
    # converting it to milliseconds. Evaluate just past the scrape boundary.
    return str(Decimal(scrape) + ONE_MILLISECOND)


def snapshot(url, path):
    previous = float(latest_successful_scrape(url))
    deadline = time.monotonic() + 25
    while time.monotonic() < deadline:
        time.sleep(0.2)
        scraped = latest_successful_scrape(url)
        if float(scraped) > previous:
            previous = float(scraped)
            at = evaluation_time(scraped)
            timestamp = query(url, SUCCESSFUL_SCRAPE, at=at)
            if not timestamp or Decimal(timestamp[0]["value"][1]) != Decimal(scraped):
                raise RuntimeError(f"Prometheus did not return the selected scrape at {scraped}")
            data = query(url, JOB, at=at)
            metrics = [(item["metric"]["__name__"], item["value"][1]) for item in data]
            has_requests = any(name == "flashlight_rpc_requests_total" for name, _ in metrics)
            quiet = all(float(value) == 0 for name, value in metrics if name in IN_FLIGHT)
            if has_requests and quiet:
                write_json(path, {"scrape_unix_seconds": scraped, "query": JOB, "data": data})
                return
    raise RuntimeError("Timed out waiting for a fresh Flashlight scrape with zero requests in flight")


def sample_values(vector):
    result = {}
    for item in vector:
        labels = item["metric"].copy()
        name = labels.pop("__name__", "")
        value = float(item["value"][1])
        if math.isfinite(value):
            result[name, tuple(sorted(labels.items()))] = value
    return result


def changes(before, after, suffix):
    return [
        {"metric": name, "labels": dict(labels), "before": before.get((name, labels), 0),
         "after": value, "delta": value - before.get((name, labels), 0)}
        for (name, labels), value in sorted(after.items()) if name.endswith(suffix)
    ]


def histogram_report(url, before, after, start, end):
    report = {}
    for item in changes(before, after, "_count"):
        name = item["metric"].removesuffix("_count")
        labels = tuple(sorted(item["labels"].items()))
        total = (name + "_sum", labels)
        count = item["delta"]
        if count > 0 and total in after:
            report[name, labels] = {
                "metric": name, "labels": item["labels"], "count": count,
                "sum": after[total] - before.get(total, 0),
                "mean": (after[total] - before.get(total, 0)) / count,
            }

    queries = {}
    families = {name.removesuffix("_bucket") for name, _ in after if name.endswith("_bucket")}
    for name in sorted(families.intersection(name for name, _ in report)):
        bucket = name + "_bucket" + JOB
        delta = f"({bucket} @ {end} - {bucket} @ {start}) or {bucket} @ {end}"
        for percentile in (50, 95, 99):
            expression = f"histogram_quantile({percentile / 100}, {delta})"
            queries[f"{name}_p{percentile}"] = expression
            for (_, labels), value in sample_values(query(url, expression, at=end)).items():
                if (name, labels) in report:
                    report[name, labels][f"p{percentile}"] = value
    return list(report.values()), queries


def observed_discontinuities(timeline, start, end):
    events = []
    for item in timeline:
        labels = item["metric"]
        name = labels["__name__"]
        is_start = name == PROCESS_START
        if not is_start and not name.endswith("_total"):
            continue
        previous = None
        for stamp, raw in item["values"]:
            value = float(raw)
            if not start <= stamp <= end or not math.isfinite(value):
                continue
            if previous is not None:
                before = previous[1]
                changed = value != before if is_start else value < before
                if changed:
                    events.append({
                        "kind": "process_restart" if is_start else "counter_reset",
                        "metric": name, "labels": {key: val for key, val in labels.items() if key != "__name__"},
                        "before": previous, "after": (stamp, value),
                    })
            previous = stamp, value
    return events


def report(url, output):
    before = json.loads((output / "prometheus-before.json").read_text(encoding="utf-8"))
    after = json.loads((output / "prometheus-after.json").read_text(encoding="utf-8"))
    start, end = before["scrape_unix_seconds"], after["scrape_unix_seconds"]
    before, after = sample_values(before["data"]), sample_values(after["data"])
    start_eval, end_eval = evaluation_time(start), evaluation_time(end)

    # Range selectors omit their left endpoint. Include both boundary scrapes.
    interval_ms = int((Decimal(end) - Decimal(start)) / ONE_MILLISECOND) + 2
    patterns = ("up|scrape_duration_seconds|flashlight_.*_in_flight|flashlight_rpc_admission_capacity|flashlight_hitch_keyspace_ready|"
                ".*_total|go_goroutines|go_memstats_heap_alloc_bytes|process_resident_memory_bytes|"
                + PROCESS_START)
    timeline_query = '{job="flashlight",__name__=~"' + patterns + '"}' + f"[{interval_ms}ms]"
    timeline = query(url, timeline_query, at=end_eval)
    discontinuities = observed_discontinuities(timeline, float(start), float(end))
    scrapes = next((item["values"] for item in timeline if item["metric"]["__name__"] == "up"), [])
    gaps = [right[0] - left[0] for left, right in zip(scrapes, scrapes[1:])]
    failed = sum(value != "1" for _, value in scrapes)
    counters = changes(before, after, "_total")
    max_gap = max(gaps, default=0)

    error = None
    if not scrapes or Decimal(str(scrapes[0][0])) != Decimal(start) or Decimal(str(scrapes[-1][0])) != Decimal(end):
        error = "Prometheus timeline is missing an expected boundary scrape"
    elif failed or max_gap > 2.5 or len(scrapes) < 2:
        error = "Prometheus missed Flashlight scrapes during the run"
    elif any(event["kind"] == "process_restart" for event in discontinuities):
        error = "The Flashlight process restarted during the run"
    elif discontinuities or any(item["delta"] < 0 for item in counters):
        error = "A Flashlight counter reset during the run"

    histograms, queries = ([], {}) if error else histogram_report(url, before, after, start_eval, end_eval)
    write_json(output / "prometheus.json", {
        "before_scrape_unix_seconds": start,
        "after_scrape_unix_seconds": end,
        "scrape": {"healthy": len(scrapes) - failed, "failed": failed, "max_gap_seconds": max_gap},
        "counters": counters,
        "histograms": histograms,
        "histogram_queries": queries,
        "timeline_query": timeline_query,
        "timeline": timeline,
        "discontinuities": discontinuities,
    })
    if error:
        raise RuntimeError(f"{error}; see prometheus.json")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("url")
    parser.add_argument("action", choices=("snapshot", "report"))
    parser.add_argument("path", type=Path)
    args = parser.parse_args()
    if args.action == "snapshot":
        snapshot(args.url, args.path)
    else:
        report(args.url, args.path)


if __name__ == "__main__":
    try:
        main()
    except (RuntimeError, OSError) as error:
        print(error, file=sys.stderr)
        sys.exit(1)
