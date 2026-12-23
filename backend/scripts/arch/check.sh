#!/usr/bin/env sh
# One-click gate: static guards G1..G6 + G8 + guard self-tests + G7 isolated
# build/race-test per package + the declaration staleness checks (DEBT-DECL-01).
# There is no baseline and no exemption flag.
#
#   sh scripts/arch/check.sh
#   sh scripts/arch/check.sh capability/audit
#   SKIP_DECL=1 sh scripts/arch/check.sh        # skip the stale checks
set -eu
backend=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
cd "$backend"
scope=${1:-}

echo "== arch guards =="
if [ -n "$scope" ]; then go run ./scripts/arch --scope "$scope"; else go run ./scripts/arch; fi

echo "== guard self-tests =="
go test -count=1 ./scripts/arch

echo "== isolated build + race tests (G7) =="
if [ -n "$scope" ]; then go run ./scripts/arch --isolated --scope "$scope"; else go run ./scripts/arch --isolated; fi

# DEBT-DECL-01: the registered declaration stale checks. The scope is not
# forwarded on purpose — a stale check outside the scoped path would be filtered
# out of the report and read as a pass.
if [ "${SKIP_DECL:-}" != "1" ]; then
    echo "== declaration staleness checks (G5-DECL-STALE) =="
    go run ./scripts/arch --decl
fi

echo "== OK =="
