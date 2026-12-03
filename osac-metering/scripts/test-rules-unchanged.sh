#!/usr/bin/env bash
# Shipped rule revisions must never change after release. Each ConfigMap
# is immutable, the admission policy blocks deleting it, and metering refuses
# to start when its database record no longer matches the file, so an edit to a
# released revision wedges every upgrade on every installed cluster. A rule
# change ships as the next revision number, never as an edit of 0001; see the
# append-only contract in charts/osac-metering/templates/rules.yaml.
set -euo pipefail

cd "$(dirname "$0")/../.."

file="osac-metering/charts/osac-metering/rules/0001-meters.yaml"

[[ -f "$file" ]] || { echo "ERROR: $file does not exist." >&2; exit 1; }

# The most recent tag that ships the rules file, by the tag's creation date
# (the tagger date of an annotated tag, the commit date of a lightweight one).
# Mixed tag families (osac/v*, osac-metering/v*) make version sort unreliable,
# so the newest tag wins.
latest_with_file() {
	local tag
	while IFS= read -r tag; do
		if git cat-file -e "$tag:$file" 2>/dev/null; then
			echo "$tag"
			return 0
		fi
	done < <(git for-each-ref 'refs/tags' --sort=-creatordate --format='%(refname:short)')
	return 0
}

latest="$(latest_with_file)"

if [[ -z "$latest" ]]; then
	# A shallow CI checkout has no tags: try to fetch them, and pass if that is
	# not possible — the check is a release gate, not a network dependency.
	if git fetch --tags --quiet 2>/dev/null; then
		latest="$(latest_with_file)"
	fi
fi

if [[ -z "$latest" ]]; then
	echo "No released tag ships $file yet; nothing to compare (first release pending)."
	exit 0
fi

# Pin every revision shipped by that release, not just the first. New files
# are allowed; edits and removals of released revisions are not.
while IFS= read -r released; do
	if ! git diff --quiet "$latest" -- "$released"; then
		echo "ERROR: released rule revision $released changed since $latest." >&2
		exit 1
	fi
done < <(git ls-tree -r --name-only "$latest" -- "${file%/*}" | grep -E '/[0-9]{4}-meters\.yaml$')
echo "Rule revisions shipped by $latest are unchanged."
