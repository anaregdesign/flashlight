"""Summarize workload and Prometheus measurements as Markdown."""

import argparse
import json
import math
from pathlib import Path
import re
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

PAIR_SETTINGS = (
    "backend", "runner_revision", "host_platform", "host_cpu", "docker_environment", "volume_driver",
    "client_revision", "client_sha256", "workload_arguments", "server_cpus", "client_cpus", "max_in_flight",
    "hitch_mode", "hitch_gateway_image_ref", "hitch_gateway_image", "hitch_gateway_cpus",
    "hitch_image_ref", "hitch_images", "hitch_seeds", "hitch_splits", "hitch_keyspace",
    "hitch_store_cpus", "hitch_operation_timeout", "indexes", "prometheus_image",
)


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


def timeline_values(prom, name, **labels):
    values = (float(value) for row in prom["timeline"] if row["metric"].get("__name__") == name
              and all(row["metric"].get(key) == expected for key, expected in labels.items())
              for _, value in row["values"])
    return [value for value in values if math.isfinite(value)]


def ratio(value, denominator, scale=1):
    return value * scale / denominator if value is not None and denominator else None


def fmt(value, digits=2):
    return "–" if value is None else f"{value:,.{digits}f}"


def admission_rows(run, prom):
    for pool in ("unary", "watch"):
        capacity = timeline_values(prom, "flashlight_rpc_admission_capacity", pool=pool)
        if not capacity:
            continue
        occupied = timeline_values(prom, "flashlight_rpc_admission_in_flight", pool=pool)
        rejections = [delta(prom, "flashlight_rpc_admission_rejections_total", pool=pool, reason=reason)
                      for reason in ("overloaded", "body_limit", "draining")]
        yield (run, pool, fmt(max(capacity), 0), fmt(max(occupied, default=None), 0),
               *(fmt(n, 0) for n in rejections))


def captures(path):
    if (path / "matrix.json").is_file():
        for case in read(path / "matrix.json"):
            yield path / case["directory"], case
    elif (path / "environment.txt").is_file() or (path / "workload.json").is_file():
        yield path, None
    else:
        for report in sorted(path.glob("*/environment.txt")):
            yield report.parent, None


def read_settings(path, case):
    required = ("complete", "environment.txt", "workload.json", "prometheus.json")
    missing = [file for file in required if not (path / file).is_file()]
    if missing:
        raise ValueError(f"{path.name} did not complete (missing {', '.join(missing)})")
    settings = dict(line.split("=", 1) for line in (path / "environment.txt").read_text().splitlines())
    if (settings.get("metadata_version") != "3" or settings.get("backend") != "hitch-sdk"
            or settings.get("hitch_mode") not in ("direct", "gateway")):
        raise ValueError(f"{path.name} uses a different capture format; use its benchmark runner revision")
    if case is None:
        return settings
    for field in ("image", "revision"):
        if settings.get(f"server_{field}") != case[field]:
            raise ValueError(f"{path.name} used a different Server {field} from its matrix plan")
    if json.loads(settings.get("workload_arguments", "null")) != case["arguments"]:
        raise ValueError(f"{path.name} used different workload arguments from its matrix plan")
    if settings.get("runner_tree") != "clean" or settings.get("client_modified") != "false" or not re.fullmatch(
            r"[a-f0-9]{40}|[a-f0-9]{64}", settings.get("client_revision", "")):
        raise ValueError(f"{path.name} requires clean runner and SDK benchmark revisions")
    return settings


def add_run(path, case, tables):
    name = path.name
    settings = read_settings(path, case)
    workload = read(path / "workload.json")
    prom = read(path / "prometheus.json")
    if case and workload["scenario"] != case["arguments"][0]:
        raise ValueError(f"{name} reported a different scenario from its matrix plan")
    tables["provenance"].append((name, settings["hitch_mode"], settings["runner_revision"], settings.get("server_revision") or "unlabeled",
                                 settings["client_revision"]))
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
    tables["admission"].extend(admission_rows(name, prom))
    overload = delta(prom, "flashlight_rpc_admission_rejections_total", reason="overloaded")
    rss = max(timeline_values(prom, "process_resident_memory_bytes"), default=None)
    ready = min(timeline_values(prom, "flashlight_hitch_keyspace_ready"), default=None)
    allocated = delta(prom, "go_memstats_alloc_bytes_total", default=None)
    direct_requests = 0
    if len(operations) == 1 and expected.keys() == by_method.keys():
        direct_requests = sum(sum(statuses.values()) for statuses in by_method.values())
    tables["resources"].append((name, fmt(scrape["healthy"], 0), fmt(scrape["failed"], 0), fmt(scrape["max_gap_seconds"], 3),
                                fmt(ratio(delta(prom, "process_cpu_seconds_total"), elapsed)),
                                fmt(ratio(workload.get("client_process_cpu_seconds"), elapsed)),
                                fmt(ratio(rss, 1 << 20), 0),
                                fmt(ratio(allocated, elapsed * (1 << 20)), 1), fmt(ratio(allocated, direct_requests), 0),
                                fmt(ready, 0), fmt(overload, 0)))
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
        commit_count, commit_total = hist(prom, "flashlight_storage_commit_duration_seconds")
        outcomes = (delta(prom, "flashlight_storage_commit_outcomes_total", outcome=outcome, default=None)
                    for outcome in ("committed", "not_applied", "unknown"))
        tables["writes"].append((name, *(fmt(value, 0) for value in outcomes),
                                fmt(ratio(commit_total, commit_count, 1000))))
    if "Query" in by_method:
        pages, rows = hist(prom, "flashlight_query_documents_returned")
        read_work = delta(prom, "flashlight_query_documents_read_total")
        tables["queries"].append((name, fmt(pages, 0), fmt(ratio(rows, pages)), fmt(ratio(read_work, pages)),
                                  fmt(ratio(delta(prom, "flashlight_query_index_entries_examined_total"), pages)),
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
        tables["batch_get"].append((name, fmt(requests, 0), fmt(requested, 0), fmt(found, 0), fmt(missing, 0),
                                    fmt(duplicate, 0), verified))
    if "List" in by_method:
        pages, rows = hist(prom, "flashlight_list_documents_returned")
        tables["lists"].append((name, fmt(pages if pages else None, 0), fmt(rows if pages else None, 0),
                                 fmt(ratio(rows, pages))))

    if case:
        return case, operations, settings
    return None


def paired_rows(runs):
    groups = {}
    for case, operations, settings in runs:
        key = (case["profile"], case["repeat"])
        group = groups.setdefault(key, {})
        if case["variant"] in group:
            raise ValueError(f"{key} contains repeated variant {case['variant']}")
        group[case["variant"]] = (operations, settings)
    for (profile, repeat), group in groups.items():
        if set(group) == {"baseline"}:
            continue
        if set(group) != {"baseline", "candidate"}:
            raise ValueError(f"{profile} round {repeat} did not capture a baseline and candidate")
        base, before = group["baseline"]
        candidate, after = group["candidate"]
        for setting in PAIR_SETTINGS:
            if not before.get(setting) or before[setting] != after.get(setting):
                raise ValueError(f"{profile} round {repeat} has mismatched or missing {setting}")
        if base.keys() != candidate.keys():
            raise ValueError(f"{profile} round {repeat} did not observe the same operations")
        for operation in sorted(base):
            first, second = base[operation], candidate[operation]
            goodput = ratio(second["successful_operations_per_second"], first["successful_operations_per_second"], 100)
            p95 = ratio(second["latency_seconds"]["p95"], first["latency_seconds"]["p95"], 100)
            yield (profile, repeat, operation, fmt(goodput - 100 if goodput is not None else None),
                   fmt(p95 - 100 if p95 is not None else None))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("paths", type=Path, nargs="+", help="one or more run or matrix directories")
    args = parser.parse_args()
    tables = {name: [] for name in ("provenance", "operations", "resources", "admission", "rpc", "transactions", "writes", "queries", "batch_get", "lists")}
    completed = 0
    for path in args.paths:
        paired = []
        runs = list(captures(path))
        if not runs:
            raise ValueError(f"no runs found in {path}")
        for captured, case in runs:
            metadata = add_run(captured, case, tables)
            completed += 1
            if metadata:
                paired.append(metadata)
        table(["Profile", "Round", "Operation", "Candidate goodput change %", "Candidate p95 change %"], list(paired_rows(paired)))

    table(["Run", "Hitch route", "Runner revision", "Server revision", "SDK benchmark revision"], tables["provenance"])
    table(["Run", "Operation", "Success/s", "p95 ms", "p99 ms", "Docs read/s", "Docs written/s", "Client errors"], tables["operations"])
    table(["Run", "Good scrapes", "Failed scrapes", "Max scrape gap s", "Server CPU cores", "Client CPU cores", "Peak RSS MiB", "Alloc MiB/s", "Alloc B/Document RPC", "Min recorded Hitch readiness", "Overload"], tables["resources"])
    table(["Run", "Pool", "Capacity", "Peak sampled in flight", "Overloaded", "Body limit", "Draining"], tables["admission"])
    table(["Run", "Method", "SDK direct successes", "Server OK", "Counts", "Server errors"], tables["rpc"])
    table(["Run", "Transaction attempts", "Successful", "Callbacks/attempt", "BatchGet RPCs/attempt", "Apply RPCs/attempt"], tables["transactions"])
    table(["Run", "Committed Hitch attempts", "Not applied", "Unknown", "Mean Hitch Apply ms"], tables["writes"])
    table(["Run", "Query pages", "Rows/page", "Covering rows decoded/page", "Hitch index rows received/page", "Stored B/decoded row", "Response B/row"], tables["queries"])
    table(["Run", "BatchGet handler requests", "Successful requested slots", "Found", "Missing", "Duplicate", "Requested = found + missing"], tables["batch_get"])
    table(["Run", "List pages", "Returned rows", "Rows/page"], tables["lists"])
    print(f"{completed} completed runs.")


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError) as error:
        print(error, file=sys.stderr)
        sys.exit(1)
