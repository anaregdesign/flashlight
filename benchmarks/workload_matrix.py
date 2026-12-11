"""Run worker profiles sequentially against one or two pinned Server images."""

import argparse
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys


REPO = Path(__file__).resolve().parent.parent

PROFILES = {
    "point-mixed": "point-mixed -workers 8 -documents 12000 -payload-bytes 1024 -batch-size 16",
    "indexed-query": "indexed-query -workers 16 -documents 10000 -payload-bytes 4096 -page-size 25",
    "indexed-query-projected": "indexed-query-projected -workers 16 -documents 10000 -payload-bytes 4096 -page-size 25",
    "hot-transaction": "hot-transaction -workers 16 -documents 1024 -hot-keys 4 -payload-bytes 128",
    "batch-ingest-single": "batch-ingest -workers 8 -payload-bytes 1024 -batch-size 1",
    "batch-ingest-batched": "batch-ingest -workers 8 -payload-bytes 1024 -batch-size 32",
    "collection-scan": "collection-scan -workers 16 -documents 20000 -payload-bytes 4096 -page-size 50",
    "collection-scan-small-page": "collection-scan -workers 8 -documents 256 -payload-bytes 8192 -page-size 1 -response-gzip=false",
    "collection-scan-normal-page": "collection-scan -workers 8 -documents 256 -payload-bytes 8192 -page-size 25 -response-gzip=false",
    "batch-enrichment": "batch-enrichment -workers 16 -documents 12000 -payload-bytes 1024 -batch-size 32",
    "batch-enrichment-duplicates": "batch-enrichment -workers 12 -documents 2048 -payload-bytes 4096 -batch-size 32 -batch-duplicate-percent 50 -batch-missing-percent 20 -batch-projected -response-gzip=false",
    "batch-enrichment-unique": "batch-enrichment -workers 12 -documents 2048 -payload-bytes 4096 -batch-size 32 -batch-duplicate-percent 0 -batch-missing-percent 20 -batch-projected -response-gzip=false",
    "indexed-export": "indexed-export -workers 8 -documents 2560 -payload-bytes 8192 -page-size 25 -response-gzip=false",
    "indexed-export-full": "indexed-export -workers 8 -documents 2560 -payload-bytes 8192 -page-size 25 -export-projected=false -response-gzip=false",
    "rolling-retention": "rolling-retention -workers 8 -documents 2048 -payload-bytes 1024",
    "rolling-retention-serial": "rolling-retention -workers 1 -documents 2048 -payload-bytes 1024",
}


def command_output(*args):
    return subprocess.check_output(args, cwd=REPO, text=True).strip()


def prepare_client(output, existing):
    if existing is not None:
        return existing.resolve(strict=True)
    binary = output / "flashlight-bench"
    arch = command_output("docker", "version", "--format", "{{.Server.Arch}}")
    env = dict(os.environ, CGO_ENABLED="0", GOOS="linux", GOARCH=arch)
    subprocess.run(
        ["go", "build", "-mod=readonly", "-trimpath", "-buildvcs=true", "-o", str(binary),
         "./sdk/cmd/flashlight-bench"], cwd=REPO, env=env, check=True,
    )
    return binary


def image_identity(image):
    template = ('{{.Id}} {{with .Config.Labels}}{{index . "io.github.anaregdesign.flashlight.backend"}} '
                '{{index . "org.opencontainers.image.revision"}}{{end}}')
    fields = command_output("docker", "image", "inspect", "--format",
                            template, image).split()
    if len(fields) < 2 or fields[1] != "hitch-sdk":
        raise ValueError(f"{image} is not a Hitch-backed Flashlight image")
    if len(fields) != 3 or not re.fullmatch(r"[a-f0-9]{40}|[a-f0-9]{64}", fields[2]):
        raise ValueError(f"{image} needs a full org.opencontainers.image.revision label from a clean checkout")
    return fields[0], fields[2]


def matrix_plan(images, profiles, args):
    for index, profile in enumerate(profiles):
        for repeat in range(1, args.repeat + 1):
            # Reverse the image order on every other profile and repetition.
            position = index + repeat
            order = images if position % 2 else list(reversed(images))
            for variant, (image, revision) in order:
                flags = shlex.split(PROFILES[profile])
                flags += ["-duration", args.duration, "-warmup", args.warmup]
                yield {
                    "directory": f"{profile}-{repeat}-{variant}",
                    "profile": profile, "repeat": repeat, "variant": variant,
                    "image": image, "revision": revision, "arguments": flags,
                }


def run(args, profiles):
    images = [("baseline", args.baseline)]
    if args.candidate is not None:
        images.append(("candidate", args.candidate))
    images = [(variant, image_identity(image)) for variant, image in images]
    output = args.output.resolve()
    if output.is_relative_to(REPO) or command_output("git", "status", "--porcelain"):
        raise ValueError("use a clean benchmark checkout and an output directory outside it")
    output.mkdir(parents=True)
    client = prepare_client(output, args.client)
    cases = list(matrix_plan(images, profiles, args))
    (output / "matrix.json").write_text(json.dumps(cases, indent=2) + "\n", encoding="utf-8")
    for case in cases:
        env = dict(os.environ, BENCH_SERVER_IMAGE=case["image"], BENCH_CLIENT_BINARY=str(client),
                   BENCH_OUTPUT_DIR=str(output / case["directory"]))
        subprocess.run([str(REPO / "benchmarks/workloads.sh"), *case["arguments"]],
                       cwd=REPO, env=env, check=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path, nargs="?", help="new directory for all run artifacts")
    parser.add_argument("--baseline", help="local baseline Server Docker image")
    parser.add_argument("--candidate", help="local candidate Server Docker image")
    parser.add_argument("--client", type=Path, help="existing Linux SDK benchmark executable")
    parser.add_argument("--profile", choices=PROFILES, action="append", help="limit the matrix to selected profiles")
    parser.add_argument("--repeat", type=int, default=1, help="repetitions per profile and image")
    parser.add_argument("--duration", default="16s", help="duration of each measured workload")
    parser.add_argument("--warmup", default="4s", help="warmup of each workload")
    parser.add_argument("--list", action="store_true", help="print profiles without running them")
    args = parser.parse_args()
    if args.list:
        for name, workload in PROFILES.items():
            print(f"{name}: {workload}")
        return
    if args.output is None or args.baseline is None or args.repeat < 1:
        parser.error("specify an output directory, --baseline, and a positive --repeat")
    profiles = list(dict.fromkeys(args.profile)) if args.profile else list(PROFILES)
    run(args, profiles)


if __name__ == "__main__":
    try:
        main()
    except (OSError, subprocess.CalledProcessError, ValueError) as error:
        print(error, file=sys.stderr)
        sys.exit(1)
