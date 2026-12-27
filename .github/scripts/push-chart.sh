#!/bin/sh
# push-chart.sh <package> <oci://registry/path> [option of helm push...]: pushes the package and prints its digest, and
# nothing else, on the standard output. Fails when Helm does not say exactly one digest. Needs HELM, the path of Helm.
set -eu

: "${HELM:?}" "${1:?the package}" "${2:?the address}"
said=$("$HELM" push "$@")
printf '%s\n' "$said" >&2

digest=$(printf '%s\n' "$said" | sed -n 's/^Digest: //p')
hex=${digest#sha256:}
case "$hex" in
*[!0-9a-f]*) hex= ;;
esac
if [ "$digest" != "sha256:$hex" ] || [ "${#hex}" -ne 64 ]; then
	echo "push-chart.sh: Helm did not say the digest of what it pushed" >&2
	exit 1
fi
printf '%s\n' "$digest"
