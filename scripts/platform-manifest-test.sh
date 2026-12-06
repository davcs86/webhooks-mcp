#!/usr/bin/env bash
# platform-tenant.yml against the platform's manifest schema (the release pinned below), and every port it names against
# the EXPOSE lines of its service's Dockerfile. Needs python3 with PyYAML and jsonschema, and network access.
set -euo pipefail
cd "$(dirname "$0")/.."

platform_tag="v0.1.2"
# <image key>=<Dockerfile>, the keys of the manifest's `images`.
dockerfiles="app=Dockerfile"

schema="$(mktemp)"
trap 'rm -f "$schema"' EXIT
curl -fsSL "https://raw.githubusercontent.com/davcs86/homelab-platform/${platform_tag}/schemas/tenant-manifest.schema.json" -o "$schema"

SCHEMA="$schema" DOCKERFILES="$dockerfiles" python3 - <<'PY'
import json
import os
import re
import sys

import yaml
from jsonschema import Draft202012Validator

manifest = yaml.safe_load(open("platform-tenant.yml"))
problems = sorted(f"{'.'.join(map(str, e.absolute_path)) or '(root)'}: {e.validator}"
                  for e in Draft202012Validator(json.load(open(os.environ["SCHEMA"]))).iter_errors(manifest))
dockerfile = dict(pair.split("=", 1) for pair in os.environ["DOCKERFILES"].split())
exposed = {}
for key, path in dockerfile.items():
    exposed[key] = {int(p) for line in open(path) if re.match(r"\s*EXPOSE\s", line, re.I) for p in re.findall(r"\b\d+\b", line)}

services = manifest.get("services", {})
named = []  # (where, service, port)


def walk(node, where):
    if isinstance(node, dict):
        if isinstance(node.get("service"), str) and isinstance(node.get("port"), int):
            named.append((where, node["service"], node["port"]))
        for k, v in node.items():
            walk(v, f"{where}.{k}")
    elif isinstance(node, list):
        for i, v in enumerate(node):
            walk(v, f"{where}[{i}]")


for section in ("routes", "provides", "probes"):
    walk(manifest.get(section, {}), section)
for name, service in services.items():
    port = ((service.get("healthcheck") or {}).get("http") or {}).get("port")
    if isinstance(port, int):
        named.append((f"services.{name}.healthcheck", name, port))
for where, service, port in named:
    image = services.get(service, {}).get("image")
    if image not in exposed:
        problems.append(f"{where}: service {service} has no Dockerfile listed in this script")
    elif port not in exposed[image]:
        problems.append(f"{where}: port {port} is not exposed by {dockerfile[image]}")
for line in problems:
    print(f"FAIL: {line}")
print(f"platform-manifest-test: {len(named)} ports checked, {len(problems)} problems")
sys.exit(1 if problems else 0)
PY
