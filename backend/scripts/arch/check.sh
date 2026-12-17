#!/usr/bin/env sh
# One-click gate: static guards G1..G6 + G8 + guard self-tests + G7 isolated
# build/race-test per package. There is no baseline and no exemption flag.
#
#   sh scripts/arch/check.sh
#   sh scripts/arch/check.sh capability/audit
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

echo "== OK =="
