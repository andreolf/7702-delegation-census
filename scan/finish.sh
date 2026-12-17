#!/bin/bash
# State read and report at one fixed block. Read-only. Run from the repo root.
# Usage: ETH_RPC_URL=... bash scan/finish.sh [block]
set -e
B=${1:-26651000}
: "${ETH_RPC_URL:?set ETH_RPC_URL to an endpoint that serves state at the block and accepts eth_call state overrides}"
T=$(date +%m%d%H%M)
python3 scan/list_signers.py data $B > data/new-signers-$T.txt
echo "signers without a state row: $(grep -c . data/new-signers-$T.txt || true)"
[ -s data/new-signers-$T.txt ] && python3 scan/state_bulk.py data/new-signers-$T.txt $B data/state-$B "x$T-"
python3 scan/report2.py data $B results results/sourcify-poisoner.json
