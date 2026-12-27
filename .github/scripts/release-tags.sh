#!/bin/sh
# Prints the tags of the release $TAG in the registry, one on each line: its version; for a final version also X.Y, when no
# higher patch of X.Y was released, and latest, when no higher version was. It fails and prints nothing when the release is
# already published or the list of releases cannot be read. A job that pushes runs it itself, just before the push: when one
# job of a workflow is run again, the outputs of the earlier jobs are those of the first run.
# Needs gh, with GH_TOKEN, GITHUB_REPOSITORY and TAG.
set -eu
LC_ALL=C
export LC_ALL

fail() {
	echo "release-tags.sh: $1" >&2
	exit 1
}

: "${TAG:?}" "${GITHUB_REPOSITORY:?}"
number='(0|[1-9][0-9]*)'
# A part of a pre-release: a number, which has no leading zero, or a word with a letter.
part='(0|[1-9][0-9]*|[0-9]*[A-Za-z][0-9A-Za-z]*)'
case "$TAG" in
*[!0-9A-Za-z.-]*) fail "not a version: $TAG" ;;
esac
printf '%s\n' "$TAG" | grep -Eqx "v$number\.$number\.$number(-$part(\.$part)*)?" || fail "not a version: $TAG"
version=${TAG#v}

# One line "page" for each page, so that no answer differs from an empty list; then "final <tag>" or "candidate <tag>" for
# each published release. A draft is not published. The answer is in a variable first: a pipe would hide a failure.
list=$(gh api --paginate "repos/$GITHUB_REPOSITORY/releases?per_page=100" \
	--jq '"page", (.[] | select(.draft | not) | "\(if .prerelease then "candidate" else "final" end) \(.tag_name)")') ||
	fail "the list of releases cannot be read"
case "$list" in
page*) ;;
*) fail "the list of releases cannot be read" ;;
esac

published=$(printf '%s\n' "$list" | awk -v tag="$TAG" '$2 == tag { n++ } END { print n + 0 }')
[ "$published" = 0 ] || fail "$TAG is already published"

case "$version" in
*-*)
	printf '%s\n' "$version"
	exit 0
	;;
esac

# The published final versions with this one, from the lowest to the highest, compared as numbers.
finals=$(printf '%s\n' "$list" "final $TAG" | sed -nE "s/^final v($number\.$number\.$number)\$/\1/p" | sort -t . -k 1,1n -k 2,2n -k 3,3n)
minor=${version%.*}
highest=$(printf '%s\n' "$finals" | tail -n 1)
highest_of_minor=$(printf '%s\n' "$finals" | awk -F . -v minor="$minor." '$1 "." $2 "." == minor { v = $0 } END { print v }')
if [ -z "$highest" ] || [ -z "$highest_of_minor" ]; then fail "the versions cannot be compared"; fi

printf '%s\n' "$version"
if [ "$highest_of_minor" = "$version" ]; then printf '%s\n' "$minor"; fi
if [ "$highest" = "$version" ]; then echo latest; fi
