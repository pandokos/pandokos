#!/bin/sh
# Refuses a release $TAG whose version is not the version and the appVersion of the chart in the tree; for a candidate, the
# part of the tag before the "-". Needs TAG.
set -eu

: "${TAG:?}"
file=deploy/helm/pandokos/Chart.yaml
version=${TAG#v}
for field in version appVersion; do
	tree=$(sed -n "s/^$field: *//p" "$file")
	if [ -z "$tree" ] || [ "$tree" != "${version%%-*}" ]; then
		echo "chart-version.sh: $file has the $field \"$tree\", and the release is $TAG" >&2
		exit 1
	fi
done
