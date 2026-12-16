#!/usr/bin/env python3
"""Check the packaged chart with Helm and PyYAML, without a cluster."""
import json
from pathlib import Path
import subprocess
import tempfile

import yaml


def render(chart, *flags):
    return subprocess.run(
        ["helm", "template", "books", chart, "-n", "library", *flags],
        text=True, capture_output=True,
    )


def manifests(chart, *flags):
    result = render(chart, *flags)
    if result.returncode:
        raise RuntimeError(result.stderr)
    items = {}
    for obj in yaml.safe_load_all(result.stdout):
        key = obj["kind"], obj["metadata"]["name"]
        assert key not in items
        items[key] = obj["spec"]
    return items


def env(container):
    return {item["name"]: item.get("value") for item in container["env"]}


def check(chart):
    indexes = [{"collection": "books", "name": "author",
                "fields": [{"path": ["", "$(FLASHLIGHT_HITCH_KEYSPACE)"], "type": "string"}]}]
    items = manifests(chart, "--set-json", "indexes=" + json.dumps(indexes),
                      "--set", "store.storageClass=disks,clusterDomain=example.org")
    assert len(items) == 8
    assert items["Service", "books"]["type"] == "ClusterIP"
    peer = items["Service", "books-peer"]
    assert peer["clusterIP"] == "None" and peer["publishNotReadyAddresses"]
    assert items["PodDisruptionBudget", "books-stores"]["minAvailable"] == 2

    hosts = [f"books-store-{i}-0.books-peer.library.svc.example.org" for i in range(1, 4)]
    seeds = ",".join(f"{i}=https://{host}:8443" for i, host in enumerate(hosts, 1))
    for i in range(1, 4):
        name = f"books-store-{i}"
        store = items["StatefulSet", name]
        assert store["serviceName"] == "books-peer" and store["replicas"] == 1
        assert store["updateStrategy"]["type"] == "OnDelete"
        assert store["volumeClaimTemplates"][0]["spec"]["storageClassName"] == "disks"
        pod = store["template"]["spec"]
        affinity = pod["affinity"]["podAntiAffinity"]["requiredDuringSchedulingIgnoredDuringExecution"]
        assert affinity[0]["topologyKey"] == "kubernetes.io/hostname"
        assert affinity[0]["labelSelector"]["matchLabels"] == peer["selector"]
        assert pod["volumes"][0]["secret"]["secretName"] == name + "-tls"
        store_env = env(pod["containers"][0])
        assert store_env["HITCH_STORE_ID"] == str(i)
        assert store_env["HITCH_STORE_SEEDS"] == seeds

    job = items["Job", "books-init"]
    assert job["backoffLimit"] == 0 and job["template"]["spec"]["restartPolicy"] == "Never"
    assert job["podFailurePolicy"]["rules"] == [
        {"action": "Ignore", "onExitCodes": {
            "containerName": "wait-for-stores", "operator": "In", "values": [137, 143]}}]
    assert job["template"]["spec"]["initContainers"][0]["args"][-3:] == hosts
    init = job["template"]["spec"]["containers"][0]
    # Kubelet expands environment references even inside serialized JSON.
    assert json.loads(env(init)["FLASHLIGHT_INDEXES"].replace("$$", "$")) == indexes
    server = items["Deployment", "books"]["template"]["spec"]["containers"][0]
    assert server["image"] == init["image"]
    assert env(init)["FLASHLIGHT_HITCH_SEEDS"] == env(server)["FLASHLIGHT_HITCH_SEEDS"] == seeds
    assert server["readinessProbe"]["exec"]["command"] == ["/usr/local/bin/flashlight-probe"]

    for flags in [("--is-upgrade",), ("--set", "initialize=false")]:
        assert ("Job", "books-init") not in manifests(chart, *flags)
    for invalid in ["server.replicas=0", "store.replicas=1", "store.image=store:latest",
                    "server.documentClientURIs=[]", "clusterDomain=bad..name",
                    "server.probeClientURI=spiffe://flashlight.test/document"]:
        assert render(chart, "--set", invalid).returncode != 0, invalid


if __name__ == "__main__":
    source = Path(__file__).resolve().parent / "flashlight-hitch"
    subprocess.run(["helm", "lint", "--strict", source], check=True)
    with tempfile.TemporaryDirectory() as directory:
        subprocess.run(["helm", "package", source, "-d", directory], check=True)
        check(next(Path(directory).glob("*.tgz")))
