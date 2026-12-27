#!/bin/sh
# package-chart.sh <directory>: packages the Helm chart for the release $TAG into the directory, as pandokos-<version>.tgz.
# The version and the appVersion of the package are the version of the tag. Those of the tree must be the same; for a
# candidate, the part of the tag before the "-". Needs TAG and HELM, the path of Helm.
set -eu

fail() {
	echo "package-chart.sh: $1" >&2
	exit 1
}

: "${TAG:?}" "${HELM:?}" "${1:?the directory of the package}"
chart=deploy/helm/pandokos
version=${TAG#v}
for field in version appVersion; do
	tree=$(sed -n "s/^$field: *//p" "$chart/Chart.yaml")
	[ "$tree" = "${version%%-*}" ] || fail "$chart/Chart.yaml has the $field \"$tree\", and the release is $TAG"
done

"$HELM" package "$chart" --version "$version" --app-version "$version" --destination "$1"
"$HELM" lint --strict "$1/pandokos-$version.tgz" -f "$chart/ci/split.yaml"
