#!/usr/bin/env python3
"""Inspect an existing Commerce deployment on its Docker host without changing it."""

import argparse
from datetime import datetime, timezone
import json
import os
from pathlib import Path, PurePosixPath
import re
import socket
import subprocess

POLICY_PATH = Path(__file__).resolve().parents[2] / "deploy/portal-container-policy.json"
DOCKER = ("docker", "--host", "unix:///var/run/docker.sock")
PRODUCTION = "https://commerce.ploos.no"
WORKER = "ploos-commerce-feeds"


class Unavailable(Exception):
    pass


def command(*args, allow_missing_unit=False):
    # Inspect the local standard Docker daemon only; never inherit a remote context.
    env = os.environ.copy()
    for key in ("DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_TLS_VERIFY", "DOCKER_CERT_PATH"):
        env.pop(key, None)
    env["LC_ALL"] = "C"
    try:
        result = subprocess.run(args, env=env, capture_output=True, text=True, timeout=10)
    except (OSError, subprocess.TimeoutExpired, UnicodeError) as exc:
        raise Unavailable from exc
    if result.returncode and not allow_missing_unit:
        raise Unavailable
    return result.stdout


def docker_json(*args):
    value = json.loads(command(*DOCKER, *args))
    if not isinstance(value, list) or len(value) != 1 or not isinstance(value[0], dict):
        raise Unavailable
    return value[0]


def unit(name):
    output = command("systemctl", "show", "--no-pager",
                     "--property=LoadState,ActiveState,UnitFileState", name,
                     allow_missing_unit=True)
    values = dict(line.split("=", 1) for line in output.splitlines() if "=" in line)
    if not values.get("LoadState") or not values.get("ActiveState"):
        raise Unavailable
    return values


def collect(container):
    def read(action):
        try:
            return action()
        except (Unavailable, ValueError):
            return None

    snapshot = {
        "hostname": socket.gethostname().split(".")[0],
        "engine": read(lambda: command(*DOCKER, "version", "--format", "{{.Server.Version}}").strip()),
        "container": read(lambda: docker_json("inspect", "--type", "container", container)),
        "caddy": read(lambda: unit("caddy.service")),
        "worker_service": read(lambda: unit(WORKER + ".service")),
        "worker_timer": read(lambda: unit(WORKER + ".timer")),
        "worker_process": read(lambda: command(*DOCKER, "ps", "--filter",
                               "name=^/" + WORKER + "$", "--format", "{{.Names}}").strip()),
    }
    net = (snapshot["container"] or {}).get("NetworkSettings") or {}
    attached = net.get("Networks") or {}
    if len(attached) == 1:
        snapshot["network"] = read(lambda: docker_json("network", "inspect", next(iter(attached))))
    return snapshot


def worker_disabled(info):
    if not info:
        return False
    inactive = info.get("ActiveState") == "inactive"
    return inactive and (info.get("LoadState") == "not-found" or (
        info.get("LoadState") in ("loaded", "masked")
        and info.get("UnitFileState") in ("disabled", "masked", "masked-runtime")
    ))


def evaluate(snapshot, args, policy):
    checks = []

    def check(name, passed, reason):
        checks.append({"check": name, "result": "PASS" if passed else "FAIL",
                       **({} if passed else {"reason": reason})})

    check("host_identity", snapshot.get("hostname") == args.expect_host,
          "run on the explicitly reviewed host")
    engine = snapshot.get("engine") or ""
    major = re.match(r"^(\d+)\.", engine)
    check("docker_engine", major is not None and int(major.group(1)) >= 28,
          "local Docker Engine 28+ was not confirmed")
    caddy = snapshot.get("caddy") or {}
    check("caddy_service", caddy.get("LoadState") == "loaded" and caddy.get("ActiveState") == "active",
          "host Caddy service is not confirmed active")
    check("scheduled_worker_service", worker_disabled(snapshot.get("worker_service")),
          "known import worker service is not confirmed disabled and inactive")
    check("scheduled_worker_timer", worker_disabled(snapshot.get("worker_timer")),
          "known import worker timer is not confirmed disabled and inactive")
    check("scheduled_worker_container", snapshot.get("worker_process") == "",
          "known feed worker is running or Docker could not be queried")

    c = snapshot.get("container")
    check("container_inspection", bool(c), "selected container could not be inspected")
    if not c:
        return checks

    config = c.get("Config") or {}
    state = c.get("State") or {}
    host = c.get("HostConfig") or {}
    net = c.get("NetworkSettings") or {}
    env = dict(item.split("=", 1) for item in (config.get("Env") or []) if "=" in item)
    labels = config.get("Labels") or {}
    check("image_identity", c.get("Image") == args.expect_image_id,
          "running image ID differs from the reviewed ID")
    check("source_revision", labels.get("org.opencontainers.image.revision") == args.expect_revision,
          "OCI source revision differs or is missing")
    check("container_health", state.get("Running") is True and not state.get("Restarting")
          and (state.get("Health") or {}).get("Status") == "healthy",
          "container is not running and healthy")
    user = (config.get("User") or "").split(":")[0]
    check("container_user", user == "portal" or (user.isdecimal() and int(user) > 0),
          "expected the portal non-root user")
    bindings = {key: value for key, value in (net.get("Ports") or {}).items() if value}
    check("loopback_port", bindings == {"8080/tcp": [
        {"HostIp": "127.0.0.1", "HostPort": str(args.port)}]},
        "expected exactly one IPv4 loopback publication for container port 8080")
    check("container_isolation", host.get("Privileged") is False
          and not host.get("PublishAllPorts") and host.get("NetworkMode") not in ("host", "none")
          and host.get("PidMode", "") != "host" and host.get("IpcMode", "") != "host",
          "privileged, host namespace or automatic port publication is not approved")
    network = snapshot.get("network") or {}
    options = network.get("Options") or {}
    check("bridge_network", len(net.get("Networks") or {}) == 1
          and network.get("Driver") == "bridge" and network.get("Internal") is False
          and options.get("com.docker.network.bridge.gateway_mode_ipv4", "nat") == "nat"
          and options.get("com.docker.network.bridge.gateway_mode_ipv6", "nat") == "nat"
          and options.get("com.docker.network.bridge.trusted_host_interfaces", "") == "",
          "expected a single NAT bridge; review direct routing separately")
    mounts = c.get("Mounts") or []
    check("catalog_volume", len(mounts) == 1 and any(
          m.get("Type") == "volume" and m.get("Name") == args.catalog_volume
          and m.get("Destination") == "/catalog" and m.get("RW") is True for m in mounts),
          "expected only the reviewed writable named catalog volume at /catalog")
    db = PurePosixPath(env.get("COMMERCE_CATALOG_DB", ""))
    check("catalog_path", db.is_absolute() and db != PurePosixPath("/catalog")
          and db.is_relative_to("/catalog") and ".." not in db.parts,
          "catalog database path must be inside the approved volume")
    check("origin", env.get("PORTAL_ORIGIN", PRODUCTION).rstrip("/") == PRODUCTION,
          "production HTTPS origin differs")
    credential = PurePosixPath(env.get("COMMERCE_ADMIN_PASSWORD_FILE", ""))
    admin_ok = (credential.is_absolute() and credential != PurePosixPath("/catalog")
                and credential.is_relative_to("/catalog") and ".." not in credential.parts
                if args.expect_admin == "enabled" else not env.get("COMMERCE_ADMIN_PASSWORD_FILE"))
    check("admin_configuration", admin_ok,
          "admin credential-file configuration differs from reviewed mode or volume")
    check("import_interval", env.get("FEED_IMPORT_INTERVAL", "") in ("", "0", "0s"),
          "initial rollout requires an unset or explicitly zero import interval")
    check("public_merchant_configuration", not env.get("MERCHANT_FEED_CONFIG"),
          "public merchant feed configuration is present")
    check("resource_limits", host.get("NanoCpus") == policy["nano_cpus"]
          and host.get("Memory") == policy["memory_bytes"]
          and host.get("MemorySwap") == policy["memory_bytes"]
          and host.get("PidsLimit") == policy["pids_limit"],
          "CPU, memory, swap or PID limit differs from repository runtime policy")
    check("restart_and_stop", (host.get("RestartPolicy") or {}).get("Name") == policy["restart"]
          and config.get("StopTimeout") == policy["stop_timeout_seconds"],
          "restart policy or graceful stop timeout differs")
    log = host.get("LogConfig") or {}
    settings = log.get("Config") or {}
    check("bounded_container_logs", log.get("Type") == policy["log_driver"]
          and settings.get("max-size") == policy["log_max_size"]
          and settings.get("max-file") == policy["log_max_files"],
          "container log rotation differs from repository runtime policy")
    return checks


def identifier(pattern, description):
    def parse(value):
        if re.fullmatch(pattern, value) is None:
            raise argparse.ArgumentTypeError(description)
        return value
    return parse


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    name = identifier(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,127}", "expected a Docker name or ID")
    parser.add_argument("--container", required=True, type=name)
    parser.add_argument("--catalog-volume", required=True, type=name)
    parser.add_argument("--expect-host", default="forseti", type=name)
    parser.add_argument("--expect-image-id", required=True,
                        type=identifier(r"sha256:[0-9a-f]{64}", "expected a full immutable image ID"))
    parser.add_argument("--expect-revision", required=True,
                        type=identifier(r"[0-9a-f]{40}", "expected a full Git commit SHA"))
    parser.add_argument("--port", type=int, required=True)
    parser.add_argument("--expect-admin", choices=("enabled", "disabled"), required=True)
    args = parser.parse_args()
    if not 1024 <= args.port <= 65535:
        parser.error("port must be between 1024 and 65535")
    with POLICY_PATH.open(encoding="utf-8") as file:
        policy = json.load(file)
    checks = evaluate(collect(args.container), args, policy)
    failed = sum(row["result"] == "FAIL" for row in checks)
    print(json.dumps({
        "schema_version": 1, "checked_at": datetime.now(timezone.utc).isoformat(),
        "scope": "read-only local host preflight",
        "passed": len(checks) - failed, "failed": failed, "checks": checks,
        "manual_gates": ["verify daemon direct routing and external port reachability",
                         "verify effective Caddy route and public HTTPS",
                         "check other worker schedulers and credential file ownership",
                         "verify catalog integrity, backup and isolated rollback",
                         "verify storefront and merchant account approvals"],
    }, indent=2))
    return 1 if failed else 0


if __name__ == "__main__":
    raise SystemExit(main())
