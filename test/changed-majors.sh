#!/bin/sh
# Prints the supported majors of PostgreSQL and Valkey whose Compose file a change touches (ADR 0080), as two
# lines for $GITHUB_OUTPUT: matrix=<JSON of strategy.matrix for the job "majors" of ci.yml> and any=true|false.
#
#   sh test/changed-majors.sh <base> [<head>]   the files that differ between the merge base of base and head
#   sh test/changed-majors.sh -                 the file names on standard input, one per line
#
# A file of a major is the base file or an overlay that up.sh selects: test/db/compose.yaml (floor),
# test/db/latest/compose.yaml, test/db/pgN/compose.yaml; test/valkey/compose.yaml (latest),
# test/valkey/floor/compose.yaml, test/valkey/valkeyN/compose.yaml. Each changed major of one product is paired
# with the default of the other (PostgreSQL's floor, Valkey's latest), the values of PANDOKOS_TEST_PG and
# PANDOKOS_TEST_VALKEY that up.sh accepts. A base that is empty or all zeros (a new branch or tag) gives no
# majors: the job test runs the floor and the latest of each on every change anyway. A base that is not in the
# history is an error, so that a shallow checkout never passes for a change without majors.
set -eu
cd "$(dirname "$0")/.."

changed=
case "${1:-}" in
    -) changed=$(cat) ;;
    *[!0]*)
        if ! git rev-parse -q --verify "$1^{commit}" >/dev/null; then
            echo "changed-majors.sh: $1 is not a commit of the history (fetch-depth: 0?)" >&2
            exit 1
        fi
        # Deleted files are left out: up.sh cannot start a major whose file the change removes.
        changed=$(git diff --name-only --no-renames --diff-filter=d "$1...${2:-HEAD}")
        ;;
esac

pg=
valkey=
major() {
    # The number between the prefix and /compose.yaml, or nothing when it is not a number.
    n=${1#"$2"}
    n=${n%/compose.yaml}
    case "$n" in
        "" | *[!0-9]*) ;;
        *) echo "$n" ;;
    esac
}
for f in $changed; do
    case "$f" in
        test/db/compose.yaml) pg="$pg floor" ;;
        test/db/latest/compose.yaml) pg="$pg latest" ;;
        test/db/pg*/compose.yaml) pg="$pg $(major "$f" test/db/pg)" ;;
        test/valkey/compose.yaml) valkey="$valkey latest" ;;
        test/valkey/floor/compose.yaml) valkey="$valkey floor" ;;
        test/valkey/valkey*/compose.yaml) valkey="$valkey $(major "$f" test/valkey/valkey)" ;;
    esac
done

# One entry per pair, in the order found: PostgreSQL's floor with Valkey's latest is one run, whichever of the
# two files changed.
include=$({
    for v in $pg; do echo "$v latest"; done
    for v in $valkey; do echo "floor $v"; done
} | awk '!seen[$0]++ { printf "%s{\"postgres\":\"%s\",\"valkey\":\"%s\"}", (n++ ? "," : ""), $1, $2 }')
printf 'matrix={"include":[%s]}\n' "$include"
if [ -n "$include" ]; then
    echo any=true
else
    echo any=false
fi
