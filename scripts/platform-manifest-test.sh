#!/usr/bin/env bash
# tenantkit: generated, do not edit
# Validates platform-tenant.yml against the edge platform's manifest schema, vendored in the kit.
set -euo pipefail
cd "$(dirname "$0")/.."
go tool tenantkit check --manifest
