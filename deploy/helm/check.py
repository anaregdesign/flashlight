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
                "fields": [{"path": ["", "$(FLASHLIGHT_DATABASE)"], "type": "string"}]}]
    # Index limits apply per collection, so a database can have more than eight.
    indexes.extend({"collection": "members", "name": f"field{i}",
                    "fields": [{"path": [f"field{i}"], "type": "string"}]} for i in range(8))
    databases = [{"name": "east", "indexes": indexes}, {"name": "west"}]
    database_flags = ("--set-json", "databases=" + json.dumps(databases))
    items = manifests(chart, *database_flags,
                      "--set", "store.storageClass=disks,clusterDomain=example.org")
    assert len(items) == 9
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
        assert store_env["HITCH_STORE_KEYSPACE_GRANTS"] == "coordinator/flashlight=east,coordinator/flashlight=west"

    job = items["Job", "books-init-0"]
    assert job["backoffLimit"] == 0 and job["template"]["spec"]["restartPolicy"] == "Never"
    assert job["podFailurePolicy"]["rules"] == [
        {"action": "Ignore", "onExitCodes": {
            "containerName": "wait-for-hitch", "operator": "In", "values": [137, 143]}}]
    assert job["template"]["spec"]["initContainers"][0]["args"][-3:] == hosts
    init = job["template"]["spec"]["containers"][0]
    # Kubelet expands environment references even inside serialized JSON.
    assert "$$(FLASHLIGHT_DATABASE)" in env(init)["FLASHLIGHT_INDEXES"]
    assert json.loads(env(init)["FLASHLIGHT_INDEXES"].replace("$$", "$")) == indexes
    server = items["Deployment", "books"]["template"]["spec"]["containers"][0]
    assert json.loads(env(server)["FLASHLIGHT_DATABASES"]) == ["east", "west"]
    assert env(init)["FLASHLIGHT_DATABASE"] == "east"
    second = items["Job", "books-init-1"]["template"]["spec"]["containers"][0]
    assert env(second)["FLASHLIGHT_DATABASE"] == "west"
    assert json.loads(env(second)["FLASHLIGHT_INDEXES"]) == []
    for invalid in [[], [{"name": "x"}, {"name": "x"}], [{"name": " "}]]:
        assert render(chart, "--set-json", "databases=" + json.dumps(invalid)).returncode != 0
    assert server["image"] == init["image"]
    assert env(init)["FLASHLIGHT_HITCH_SEEDS"] == env(server)["FLASHLIGHT_HITCH_SEEDS"] == seeds
    assert env(init)["FLASHLIGHT_HITCH_MODE"] == env(server)["FLASHLIGHT_HITCH_MODE"] == "direct"
    assert "FLASHLIGHT_HITCH_ENDPOINT" not in env(server)
    assert ("Deployment", "books-gateway") not in items
    assert server["readinessProbe"]["exec"]["command"] == ["/usr/local/bin/flashlight-probe"]

    gateway = manifests(chart, *database_flags, "--set", "hitch.mode=gateway,hitch.principal=reader")
    endpoint = "books-gateway.library.svc.cluster.local"
    gw = gateway["Deployment", "books-gateway"]
    assert gw["replicas"] == 2
    assert gateway["Service", "books-gateway"]["selector"] == gw["selector"]["matchLabels"]
    gw_env = env(gw["template"]["spec"]["containers"][0])
    assert gw_env["HITCH_GATEWAY_SIGNING_KEY_FILE"] == "/signing/signing-key"
    assert {v["secret"]["secretName"] for v in gw["template"]["spec"]["volumes"]} == {
        "books-gateway-signing", "books-gateway-tls", "books-coordinator-tls"}
    policy = gateway["NetworkPolicy", "books-gateway"]
    assert policy["policyTypes"] == ["Egress"]
    assert policy["egress"] == [
        {"ports": [{"protocol": "UDP", "port": 53}, {"protocol": "TCP", "port": 53}]},
        {"to": [{"podSelector": gw["selector"]}], "ports": [{"protocol": "TCP", "port": 8443}]}]
    assert gw_env["HITCH_STORE_SEEDS"] == seeds.replace("example.org", "cluster.local")
    assert json.loads(gw_env["HITCH_GATEWAY_PRINCIPALS"]) == [
        dict(role="client", id="reader", keyspaces=["east", "west"],
             cert_file="/tls/coordinator/cert.pem", key_file="/tls/coordinator/key.pem")]
    assert gateway["Job", "books-init-0"]["template"]["spec"]["initContainers"][0]["args"][-1] == endpoint
    for key in [("Deployment", "books"), ("Job", "books-init-0"), ("Job", "books-init-1")]:
        selector = policy["podSelector"]["matchLabels"]
        assert selector["hitch-route"] == "gateway"
        assert selector.items() <= gateway[key]["template"]["metadata"]["labels"].items()
        pod = gateway[key]["template"]["spec"]
        client = env(pod["containers"][0])
        assert client["FLASHLIGHT_HITCH_MODE"] == "gateway"
        assert client["FLASHLIGHT_HITCH_ENDPOINT"] == f"https://{endpoint}:8443"
        assert "FLASHLIGHT_HITCH_SEEDS" not in client
        secrets = {v["secret"]["secretName"] for v in pod["volumes"]}
        assert "books-client-tls" in secrets and not (secrets & {
            "books-coordinator-tls", "books-gateway-tls", "books-gateway-signing"})

    for flags in [("--is-upgrade",), ("--set", "initialize=false")]:
        existing = manifests(chart, *database_flags, *flags)
        assert not any(kind == "Job" for kind, _ in existing)
        container = existing["Deployment", "books"]["template"]["spec"]["containers"][0]
        assert json.loads(env(container)["FLASHLIGHT_DATABASES"]) == ["east", "west"]
    for invalid in ["hitch.mode=auto", "hitch.principal=bad/id", "gateway.replicas=0", "gateway.image=gateway:latest",
                    "server.replicas=0", "store.replicas=1", "store.image=store:latest",
                    "server.documentClientURIs=[]", "clusterDomain=bad..name",
                    "server.probeClientURI=spiffe://flashlight.test/document"]:
        assert render(chart, "--set", invalid).returncode != 0, invalid


if __name__ == "__main__":
    source = Path(__file__).resolve().parent / "flashlight-hitch"
    subprocess.run(["helm", "lint", "--strict", source], check=True)
    with tempfile.TemporaryDirectory() as directory:
        subprocess.run(["helm", "package", source, "-d", directory], check=True)
        check(next(Path(directory).glob("*.tgz")))
