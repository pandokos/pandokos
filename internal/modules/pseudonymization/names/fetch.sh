#!/bin/sh
# Downloads the sources of the lists of names, as sources.json lists them, into local/names-raw.
# It stops at the first failure and prints the SHA-256 of each file; namesgen then writes data/.
set -eu

here=$(cd "$(dirname "$0")" && pwd)
raw=$(cd "$here/../../../.." && pwd)/local/names-raw
mkdir -p "$raw"

# One "name address" line for each source.
awk -F'"' '$2 == "name" { name = $4 } $2 == "address" { print name, $4 }' "$here/sources.json" >"$raw/.sources"

while read -r name address; do
	if [ -s "$raw/$name" ]; then
		echo "$name: already downloaded" >&2
		continue
	fi
	curl -fsSL --retry 2 --max-time 300 -A pandokos-names/1.0 -o "$raw/$name.part" "$address" || {
		echo "$name: the download failed" >&2
		exit 1
	}
	mv "$raw/$name.part" "$raw/$name"
done <"$raw/.sources"

while read -r name _; do
	(cd "$raw" && sha256sum "$name")
done <"$raw/.sources"
rm -f "$raw/.sources"
