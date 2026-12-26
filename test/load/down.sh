#!/bin/sh
# Stops the services of the load harness and discards their data. The reports in local/load stay.
set -eu
cd "$(dirname "$0")/../.."
docker compose -f test/load/compose.yaml down -v
