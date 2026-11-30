#!/bin/sh
# Stops the test Valkey (either version) and discards its data.
set -eu
cd "$(dirname "$0")/../.."
docker compose -f test/valkey/compose.yaml down -v
