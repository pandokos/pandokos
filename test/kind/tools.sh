#!/bin/sh
# Downloads the tools pinned in tools.lock into local/tools, verifying each checksum.
# Idempotent: a tool already present with the pinned checksum is left alone.
set -eu

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
lock=$here/tools.lock
dest=${TOOLS_DIR:-$root/local/tools}

case $(uname -m) in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) echo "tools.sh: unsupported architecture $(uname -m)" >&2; exit 1 ;;
esac

get() { sed -n "s/^$1=//p" "$lock"; }

mkdir -p "$dest"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

verify() { # file sum
	printf '%s  %s\n' "$2" "$1" | sha256sum -c - >/dev/null 2>&1
}

# fetch name url sum -> $tmp/name.download, refusing a mismatch
fetch() {
	curl -fsSL --retry 3 -o "$tmp/$1.download" "$2"
	if ! verify "$tmp/$1.download" "$3"; then
		echo "tools.sh: checksum mismatch for $1 ($2)" >&2
		exit 1
	fi
}

# present name version: marks the installed version, so a bumped pin reinstalls
present() { [ -x "$dest/$1" ] && [ "$(cat "$dest/.$1.version" 2>/dev/null)" = "$2-$3" ]; }

install_raw() { # name version url sum
	if present "$1" "$2" "$4"; then return; fi
	fetch "$1" "$3" "$4"
	install -m 0755 "$tmp/$1.download" "$dest/$1"
	printf '%s' "$2-$4" >"$dest/.$1.version"
}

install_tar() { # name version url sum member
	if present "$1" "$2" "$4"; then return; fi
	fetch "$1" "$3" "$4"
	mkdir "$tmp/x-$1"
	tar -xzf "$tmp/$1.download" -C "$tmp/x-$1"
	install -m 0755 "$tmp/x-$1/$5" "$dest/$1"
	printf '%s' "$2-$4" >"$dest/.$1.version"
}

v=$(get helm); install_tar helm "$v" "https://get.helm.sh/helm-$v-linux-$arch.tar.gz" "$(get "helm.sha256.$arch")" "linux-$arch/helm"
v=$(get helm3); install_tar helm3 "$v" "https://get.helm.sh/helm-$v-linux-$arch.tar.gz" "$(get "helm3.sha256.$arch")" "linux-$arch/helm"
v=$(get kind); install_raw kind "$v" "https://kind.sigs.k8s.io/dl/$v/kind-linux-$arch" "$(get "kind.sha256.$arch")"
v=$(get kubectl); install_raw kubectl "$v" "https://dl.k8s.io/release/$v/bin/linux/$arch/kubectl" "$(get "kubectl.sha256.$arch")"
v=$(get kubeconform); install_tar kubeconform "$v" "https://github.com/yannh/kubeconform/releases/download/$v/kubeconform-linux-$arch.tar.gz" "$(get "kubeconform.sha256.$arch")" kubeconform

echo "tools.sh: tools ready in $dest"
