#!/bin/sh
# Publishes the chart as the release does, with the scripts of the release, to the registry of test/chart/compose.yaml: as a
# candidate and as a final version. Each is pulled by digest and rendered with both Helm versions, and the render must be the
# one of the directory. Needs make chart-tools and docker compose -f test/chart/compose.yaml up -d --wait.
set -eu

cd "$(dirname "$0")/../.."
address=oci://127.0.0.1:55000/pandokos/charts
chart=deploy/helm/pandokos
version=$(sed -n 's/^version: *//p' "$chart/Chart.yaml")
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

for released in "$version-rc.1" "$version"; do
	TAG=v$released
	HELM=local/tools/helm
	export TAG HELM
	sh .github/scripts/package-chart.sh "$work/$released"
	digest=$(sh .github/scripts/push-chart.sh "$work/$released/pandokos-$released.tgz" "$address" --plain-http)
	for tool in helm helm3; do
		HELM=local/tools/$tool
		pulled=$work/$released-$tool
		mkdir "$pulled"
		sh .github/scripts/check-chart.sh "$address/pandokos@$digest" "$pulled" --plain-http
		for values in "$chart"/ci/*.yaml; do
			"$HELM" template pandokos "$pulled"/*.tgz --namespace pandokos -f "$values" >"$work/pulled.yaml"
			"$HELM" template pandokos "$chart" --namespace pandokos -f "$values" >"$work/directory.yaml"
			# The only difference of a candidate is its version.
			sed "s/$version-rc\.1/$version/g" "$work/pulled.yaml" | diff "$work/directory.yaml" - || {
				echo "registry.sh: with $values, $tool does not render the published chart as the directory" >&2
				exit 1
			}
		done
	done
done
echo "registry.sh: the published chart is the chart of the directory"
