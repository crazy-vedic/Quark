#!/usr/bin/env bash
# Print the go test flag that selects one part of a package's tests.
#
# Usage: test-shard.sh INDEX/TOTAL DIR     e.g. test-shard.sh 2/3 tests/e2e/tui
#
# Tests are dealt out in turn, in file order. The last part skips the tests of
# the other parts instead of naming its own, so every test runs in some part,
# also one that this script does not find.
set -euo pipefail

if [[ $# -ne 2 || ! "$1" =~ ^([1-9][0-9]*)/([1-9][0-9]*)$ ]]; then
    echo "usage: test-shard.sh INDEX/TOTAL DIR" >&2
    exit 2
fi
index="${BASH_REMATCH[1]}"
total="${BASH_REMATCH[2]}"
if ((index > total)); then
    echo "test-shard.sh: part $index of $total does not exist" >&2
    exit 2
fi

names="$(cat "$2"/*_test.go | sed -n 's/^func \(Test[A-Za-z0-9_]*\)(.*/\1/p' | grep -vx TestMain)"
flag=-run
[[ "$index" -eq "$total" ]] && flag=-skip
awk -v i="$index" -v n="$total" -v flag="$flag" '
    { part = (NR - 1) % n + 1 }
    (flag == "-run" && part == i) || (flag == "-skip" && part != n) {
        list = list sep $0; sep = "|"
    }
    END {
        if (list == "") { if (flag == "-run") print "-run=^$"; exit }
        print flag "=^(" list ")$"
    }' <<<"$names"
