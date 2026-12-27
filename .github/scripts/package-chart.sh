#!/bin/sh
# package-chart.sh <directory>: packages the Helm chart for the release $TAG into the directory, as pandokos-<version>.tgz.
# The version and the appVersion of the package are the version of the tag; the tree must have them. Needs TAG and HELM, the path of Helm.
set -eu

: "${TAG:?}" "${HELM:?}" "${1:?the directory of the package}"
chart=deploy/helm/pandokos
version=${TAG#v}

sh .github/scripts/chart-version.sh
"$HELM" package "$chart" --version "$version" --app-version "$version" --destination "$1"
"$HELM" lint --strict "$1/pandokos-$version.tgz" -f "$chart/ci/split.yaml"
