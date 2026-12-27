#!/bin/sh
# check-chart.sh <oci://chart@sha256:digest> <directory> [option of helm pull...]: pulls the chart by digest into the
# directory, which is made here or empty, and checks that its version and its appVersion are those of the release $TAG and that it
# runs the two images of that release and no other. Needs TAG and HELM, the path of Helm.
set -eu

fail() {
	echo "check-chart.sh: $1" >&2
	exit 1
}

: "${TAG:?}" "${HELM:?}" "${1:?the chart}" "${2:?the directory}"
reference=$1
directory=$2
shift 2
version=${TAG#v}
case "$reference" in
oci://*@sha256:*) ;;
*) fail "not a reference by digest: $reference" ;;
esac

# Helm does not make the directory.
mkdir -p "$directory"
"$HELM" pull "$reference" --destination "$directory" "$@"
set -- "$directory"/*.tgz
if [ $# -ne 1 ] || [ ! -f "$1" ]; then fail "$directory does not hold one package"; fi

shown=$("$HELM" show chart "$1")
for field in version appVersion; do
	got=$(printf '%s\n' "$shown" | sed -n "s/^$field: *//p")
	[ "$got" = "$version" ] || fail "the chart has the $field \"$got\", and the release is $TAG"
done

# The values file with the recognizer, so that both images are in the render.
rendered=$("$HELM" template pandokos "$1" -f deploy/helm/pandokos/ci/recognizer.yaml)
images=$(printf '%s\n' "$rendered" | sed -n 's/^[ -]*image: *//p' | tr -d '"' | LC_ALL=C sort -u)
want=$(printf '%s\n' "ghcr.io/pandokos/pandokos:$version" "ghcr.io/pandokos/pandokos-recognizer:$version" | LC_ALL=C sort)
[ "$images" = "$want" ] || fail "the chart runs the images
$images
and the release has
$want"
echo "the chart is of $version and runs its images"
