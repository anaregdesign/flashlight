"""Summarize workload and Prometheus measurements as Markdown."""

import argparse
import json
import math
from pathlib import Path
import sys


RPC_METHODS = {
    "get": "Get",
    "batch_get": "BatchGet",
    "batch_get_enrichment": "BatchGet",
    "list_page": "List",
    "query_first_page": "Query",
    "query_next_page": "Query",
    "query_export_page": "Query",
    "patch_activity": "Apply",
    "patch_indexed": "Apply",
    "apply_insert_batch": "Apply",
    "apply_replace": "Apply",
}


def read(path):
    return json.loads(path.read_text(encoding="utf-8"))


def table(headers, rows):
    if not rows:
        return
    for row in [headers, ["---"] * len(headers), *rows]:
        print("| " + " | ".join(str(value).replace("|", r"\|") for value in row) + " |")
    print()


def series(prom, family, name, **labels):
    return [row for row in prom[family] if row["metric"] == name
            and all(row["labels"].get(key) == value for key, value in labels.items())]


def delta(prom, name, *, default=0, **labels):
    rows = series(prom, "counters", name, **labels)
    return sum(row["delta"] for row in rows) if rows else default


def hist(prom, name, **labels):
    rows = series(prom, "histograms", name, **labels)
    count = sum(row["count"] for row in rows)
    total = sum(row["sum"] for row in rows)
    return count, total


def timeline_values(prom, name):
    values = (float(value) for row in prom["timeline"] if row["metric"].get("__name__") == name
              for _, value in row["values"])
    return [value for value in values if math.isfinite(value)]


def gauge_change(prom, name):
    values = timeline_values(prom, name)
    return values[-1] - values[0] if len(values) >= 2 else None


def ratio(value, denominator, scale=1):
    return value * scale / denominator if value is not None and denominator else None


def fmt(value, digits=2):
    return "–" if value is None else f"{value:,.{digits}f}"


def captures(path):
    if (path / "matrix.json").is_file():
        for case in read(path / "matrix.json"):
            yield path / case["directory"], case
    elif (path / "workload.json").is_file():
        yield path, None
    else:
        for report in sorted(path.glob("*/workload.json")):
            yield report.parent, None


def add_run(path, case, tables):
    name = path.name
    workload = read(path / "workload.json")
    prom = read(path / "prometheus.json")
    elapsed = workload["elapsed_seconds"]
    operations = workload["operations"]
    expected = {}
    for operation, op in sorted(operations.items()):
        if method := RPC_METHODS.get(operation):
            expected[method] = expected.get(method, 0) + op["successes"]
        errors = ", ".join(f"{code} {count}" for code, count in sorted((op["errors_by_code"] or {}).items()))
        tables["operations"].append(
            (name, operation, fmt(op["successful_operations_per_second"], 0),
             fmt(1000 * op["latency_seconds"]["p95"]), fmt(1000 * op["latency_seconds"]["p99"]),
             fmt(ratio(op["documents_read"], elapsed), 0), fmt(ratio(op["documents_written"], elapsed), 0), errors or "–")
        )

    counters = series(prom, "counters", "flashlight_rpc_requests_total")
    by_method = {}
    for row in counters:
        if row["delta"]:
            method, code = row["labels"]["method"], row["labels"]["code"]
            by_method.setdefault(method, {})[code] = row["delta"]
    scrape = prom["scrape"]
    overload = delta(prom, "flashlight_rpc_admission_rejections_total", reason="overloaded")
    rss = max(timeline_values(prom, "process_resident_memory_bytes"), default=None)
    hits = delta(prom, "tarp_cache_hits_total")
    misses = delta(prom, "tarp_cache_misses_total")
    allocated = delta(prom, "go_memstats_alloc_bytes_total", default=None)
    direct_requests = 0
    if len(operations) == 1 and expected.keys() == by_method.keys():
        direct_requests = sum(sum(statuses.values()) for statuses in by_method.values())
    tables["resources"].append((name, fmt(scrape["healthy"], 0), fmt(scrape["failed"], 0), fmt(scrape["max_gap_seconds"], 3),
                                fmt(ratio(delta(prom, "process_cpu_seconds_total"), elapsed)),
                                fmt(ratio(workload.get("client_process_cpu_seconds"), elapsed)),
                                fmt(ratio(rss, 1 << 20), 0),
                                fmt(ratio(allocated, elapsed * (1 << 20)), 1), fmt(ratio(allocated, direct_requests), 0),
                                fmt(ratio(hits, hits + misses, 100)), fmt(overload, 0)))
    for method in sorted(by_method.keys() | expected.keys()):
        statuses = by_method.get(method, {}).copy()
        ok = statuses.pop("ok", 0)
        wanted = expected.get(method)
        status = "matches" if wanted == ok else "differs"
        if wanted is None:
            status = "–"
        tables["rpc"].append((name, method, fmt(wanted, 0), fmt(ok, 0), status,
                              ", ".join(f"{code} {fmt(total, 0)}" for code, total in sorted(statuses.items())) or "–"))
    if "transaction" in operations:
        op = operations["transaction"]
        attempts = op["attempts"]
        tables["transactions"].append((name, fmt(attempts, 0), fmt(op["successes"], 0),
                                       fmt(ratio(op.get("transaction_callbacks"), attempts)),
                                       fmt(ratio(sum(by_method.get("BatchGet", {}).values()), attempts)),
                                       fmt(ratio(sum(by_method.get("Apply", {}).values()), attempts))))
    if "Apply" in by_method:
        group_count, group_total = hist(prom, "flashlight_storage_commit_requests")
        wait_count, wait_total = hist(prom, "flashlight_storage_apply_lock_wait_seconds")
        commit_count, commit_total = hist(prom, "flashlight_storage_commit_duration_seconds")
        group_stops = series(prom, "counters", "flashlight_storage_apply_group_stops_total")
        stop_reasons = ", ".join(f"{row['labels']['reason']} {fmt(row['delta'], 0)}" for row in group_stops if row["delta"])
        tables["writes"].append((name, fmt(delta(prom, "tarp_apply_commits_total"), 0), fmt(ratio(group_total, group_count)),
                                fmt(ratio(wait_total, wait_count, 1000)), fmt(ratio(commit_total, commit_count, 1000)),
                                fmt(delta(prom, "flashlight_storage_apply_records_total", kind="document"), 0),
                                fmt(delta(prom, "flashlight_storage_apply_records_total", kind="index"), 0), stop_reasons or "–"))
    if "Query" in by_method:
        pages, rows = hist(prom, "flashlight_query_documents_returned")
        read_work = delta(prom, "flashlight_query_documents_read_total")
        _, document_read = hist(prom, "flashlight_storage_phase_duration_seconds", operation="Query", phase="document_read")
        _, page = hist(prom, "flashlight_storage_phase_duration_seconds", operation="Query", phase="page")
        tables["queries"].append((name, fmt(pages, 0), fmt(ratio(rows, pages)), fmt(ratio(read_work, pages)),
                                  fmt(ratio(delta(prom, "flashlight_query_index_entries_examined_total"), pages)),
                                  fmt(ratio(document_read + page, pages, 1000), 3),
                                  fmt(ratio(delta(prom, "flashlight_query_document_bytes_read_total", default=None), read_work), 0),
                                  fmt(ratio(workload.get("response_body_bytes", {}).get("Query"), rows), 0)))
    if "BatchGet" in by_method:
        requests = sum(by_method["BatchGet"].values())
        requested, found, missing, duplicate = (
            delta(prom, "flashlight_batch_get_keys_total", kind=kind, default=None)
            for kind in ("requested", "found", "missing", "duplicate")
        )
        if None in (requested, found, missing):
            verified = "unavailable"
        elif not by_method["BatchGet"].get("ok"):
            verified = "no successful requests" if requested == found == missing == 0 else "differs"
        else:
            verified = "matches" if requested == found + missing else "differs"
        lookups = delta(prom, "flashlight_storage_read_work_total", operation="BatchGet", default=None)
        tables["batch_get"].append((name, fmt(requests, 0), fmt(requested, 0), fmt(found, 0), fmt(missing, 0),
                                    fmt(duplicate, 0), verified, fmt(lookups, 0), fmt(ratio(lookups, requests))))
    if "List" in by_method:
        pages, rows = hist(prom, "flashlight_list_documents_returned")
        candidates = delta(prom, "flashlight_storage_read_work_total", operation="List", default=None)
        tables["lists"].append((name, fmt(pages if pages else None, 0), fmt(rows if pages else None, 0),
                                 fmt(candidates, 0), fmt(ratio(candidates, rows))))
    if workload["scenario"] == "rolling-retention":
        tables["retention"].append((name, fmt(gauge_change(prom, "tarp_live_keys"), 0),
                                    *(fmt(ratio(gauge_change(prom, metric), 1 << 20), 2)
                                      for metric in ("tarp_selected_data_bytes", "tarp_obsolete_put_bytes", "tarp_tombstone_bytes")),
                                    fmt(ratio(delta(prom, "tarp_compaction_unlinked_bytes_total"), 1 << 20), 2)))
    for row in prom["histograms"]:
        family = row["metric"]
        if family in {"flashlight_storage_phase_duration_seconds", "tarp_commit_phase_duration_seconds"}:
            labels = ", ".join(value for key, value in sorted(row["labels"].items()) if key not in {"job", "instance"})
            tables["phases"].append((name, family, labels, fmt(row["count"], 0), fmt(row["sum"], 3), fmt(row["mean"] * 1000, 3)))

    if case:
        settings = dict(line.split("=", 1) for line in (path / "environment.txt").read_text().splitlines() if "=" in line)
        if settings.get("server_image") != case["image"]:
            raise ValueError(f"{name} ran a different Server image from its matrix plan")
        return case, operations, settings
    return None


def paired_rows(runs):
    groups = {}
    for case, operations, settings in runs:
        key = (case["profile"], case["repeat"])
        groups.setdefault(key, {})[case["variant"]] = (operations, settings)
    for (profile, repeat), group in groups.items():
        if set(group) != {"baseline", "candidate"}:
            continue
        base, before = group["baseline"]
        candidate, after = group["candidate"]
        if not before.get("client_sha256") or before["client_sha256"] != after.get("client_sha256"):
            raise ValueError(f"{profile} round {repeat} has different SDK benchmark executables")
        for setting in ("workload_arguments", "server_cpus", "client_cpus", "max_in_flight",
                        "tarp_value_cache_bytes", "tarp_target_segment_bytes", "prometheus_image"):
            if before.get(setting) != after.get(setting):
                raise ValueError(f"{profile} round {repeat} used different {setting}")
        for operation in sorted(base.keys() & candidate.keys()):
            first, second = base[operation], candidate[operation]
            goodput = ratio(second["successful_operations_per_second"], first["successful_operations_per_second"], 100)
            p95 = ratio(second["latency_seconds"]["p95"], first["latency_seconds"]["p95"], 100)
            yield (profile, repeat, operation, fmt(goodput - 100 if goodput is not None else None),
                   fmt(p95 - 100 if p95 is not None else None))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("paths", type=Path, nargs="+", help="one or more run or matrix directories")
    parser.add_argument("--phases", action="store_true", help="include storage and Tarp phase observations")
    args = parser.parse_args()
    tables = {name: [] for name in ("operations", "resources", "rpc", "transactions", "writes", "queries", "batch_get", "lists", "retention", "phases")}
    completed = 0
    incomplete = []
    for path in args.paths:
        paired = []
        for captured, case in captures(path):
            if not all((captured / file).is_file() for file in ("workload.json", "prometheus.json")):
                incomplete.append(captured.name)
                continue
            metadata = add_run(captured, case, tables)
            completed += 1
            if metadata:
                paired.append(metadata)
        table(["Profile", "Round", "Operation", "Candidate goodput change %", "Candidate p95 change %"], list(paired_rows(paired)))

    table(["Run", "Operation", "Success/s", "p95 ms", "p99 ms", "Docs read/s", "Docs written/s", "Client errors"], tables["operations"])
    table(["Run", "Good scrapes", "Failed scrapes", "Max scrape gap s", "Server CPU cores", "Client CPU cores", "Peak RSS MiB", "Alloc MiB/s", "Alloc B/direct RPC", "Tarp cache hit %", "Overload"], tables["resources"])
    table(["Run", "Method", "SDK direct successes", "Server OK", "Counts", "Server errors"], tables["rpc"])
    table(["Run", "Transaction attempts", "Successful", "Callbacks/attempt", "BatchGet RPCs/attempt", "Apply RPCs/attempt"], tables["transactions"])
    table(["Run", "Tarp commits", "Requests/commit", "Mean Apply wait ms", "Mean commit ms", "Document records", "Index records", "Grouping stops"], tables["writes"])
    table(["Run", "Query pages", "Rows/page", "Document reads/page", "Index entries/page", "Read + page ms/page", "Stored B/read", "Response B/row"], tables["queries"])
    table(["Run", "BatchGet handler requests", "Successful requested slots", "Found", "Missing", "Duplicate", "Requested = found + missing", "Physical lookup attempts", "Lookups/request"], tables["batch_get"])
    table(["Run", "List pages", "Returned rows", "Decoded candidates", "Candidates/row"], tables["lists"])
    table(["Run", "Live key change", "Selected DATA change MiB", "Obsolete Put change MiB", "Tombstone change MiB", "Unlinked MiB"], tables["retention"])
    if args.phases:
        table(["Run", "Histogram", "Labels", "Observations", "Sum s", "Mean ms"], tables["phases"])
    print(f"{completed} completed runs.")
    if incomplete:
        print("Incomplete runs: " + ", ".join(incomplete))


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError) as error:
        print(error, file=sys.stderr)
        sys.exit(1)
