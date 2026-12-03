#!/usr/bin/env bash
# Offline smoke test: every med invocation goes to a stub, never to a node or keyring.
set -euo pipefail
script=$(dirname "$0")/../test_upgrade_rc2.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export NODE_HOME="$work/home" MED="$work/mock-med" CHAIN_ID=fixture NODE=tcp://invalid:1 WAIT_SECONDS=1
export PROPOSER=fixture-key TRACK="$work/tx.log"
mkdir -p "$NODE_HOME/config" "$NODE_HOME/data"
printf '%s\n' '{"chain_id":"fixture"}' > "$NODE_HOME/config/genesis.json"
cat > "$MED" <<'MOCK'
#!/usr/bin/env bash
set -eu
case "$1 $2 ${3:-}" in
  'status '*) jq -n --arg h "${MOCK_HEIGHT:-123}" '{node_info:{network:"fixture"},sync_info:{latest_block_height:$h,latest_block_time:"2026-12-03T07:58:35.000000001Z",catching_up:false}}' ;;
  'query block --type=height') [[ $4 == 103 ]] || exit 2; printf '%s\n' '{"header":{"chain_id":"fixture","height":"103","time":"2026-12-03T07:56:55Z"}}' ;;
  'query gov params') printf '%s\n' '{"params":{"min_deposit":[{"amount":"9","denom":"umec"}],"voting_period":"5m0s"}}' ;;
  'query upgrade authority') printf '%s\n' '{"address":"fixture-authority"}' ;;
  'query upgrade plan') empty_plan='{}'; printf '%s\n' "${MOCK_PLAN:-$empty_plan}" ;;
  'query upgrade applied') jq -n --arg h "${MOCK_APPLIED:-0}" '{height:$h}' ;;
  'query gov proposal') printf '%s\n' '{"proposal":{"status":"PROPOSAL_STATUS_VOTING_PERIOD","messages":[{"type":"/cosmos.upgrade.v1beta1.MsgSoftwareUpgrade","value":{"plan":{"name":"v3.0.0.rc2","height":"500"}}}]}}' ;;
  'tx gov submit-proposal') printf 'proposal\n' >> "$TRACK"; printf '%s\n' '{"code":0,"txhash":"MOCK"}' ;;
  'tx gov vote') printf 'vote\n' >> "$TRACK"; printf '%s\n' '{"code":0,"txhash":"MOCK"}' ;;
  'query tx MOCK') printf '%s\n' '{"code":0,"events":[{"type":"submit_proposal","attributes":[{"key":"proposal_id","value":"42"}]}]}' ;;
  'query upgrade module-versions') printf '%s\n' '{"module_versions":[{"name":"wupgrade","version":"1"}]}' ;;
  *) printf 'Unexpected mock command: %s\n' "$*" >&2; exit 1 ;;
esac
MOCK
chmod +x "$MED"
drive() { bash "$script" "$@"; }
reject() { if "$@"; then printf 'Unexpected success: %s\n' "$*" >&2; exit 1; fi; }
plan='{"plan":{"name":"v3.0.0.rc2","height":"500"}}'
unset MOCK_HEIGHT MOCK_APPLIED MOCK_PLAN
drive preview 500 | jq -e '.deposit == "9umec" and .messages[0].plan == {name:"v3.0.0.rc2",height:"500",info:""}' >/dev/null
MOCK_PLAN="$plan" reject drive propose 500
reject drive vote 42 501
[[ ! -e $TRACK ]]
[[ $(drive propose 500) == 'proposal_id=42 upgrade_height=500' ]]
drive vote 42 500
[[ $(<"$TRACK") == $'proposal\nvote' ]]
MOCK_PLAN="$plan" drive check-plan 500
reject drive check-plan 500
printf '%s\n' '{"name":"v3.0.0.rc2","height":500}' > "$NODE_HOME/data/upgrade-info.json"
drive wait-halt 500
MOCK_HEIGHT=501 MOCK_APPLIED=499 reject drive verify 500
MOCK_HEIGHT=501 MOCK_APPLIED=500 drive verify 500
# 16:30 +08 is 08:30 UTC: 1885 seconds after block 123 at 5s/block => height 500.
T='2026-12-03 16:30:00 +08:00'
reject drive preview '2026-12-03 16:30:00'
reject drive preview '2026-02-30 16:30:00 +08:00'
reject drive propose '2026-12-03 15:50:00 +08:00' # past in chain time
reject drive propose '2026-12-03 16:01:00 +08:00' # shorter than the voting period
drive preview "$T" | jq -e '.messages[0].plan == {name:"v3.0.0.rc2",height:"500",info:""}' >/dev/null
[[ ! -f "$NODE_HOME/v3.0.0.rc2-drill.json" ]]
[[ $(drive propose "$T") == 'proposal_id=42 upgrade_height=500' ]]
reject drive vote 43 "$T"
reject drive check-plan '2026-12-03 16:30:01 +08:00'
MOCK_HEIGHT=300 drive vote 42 "$T" # later stages must never estimate again
MOCK_PLAN="$plan" drive check-plan "$T"
drive wait-halt "$T"
MOCK_HEIGHT=501 MOCK_APPLIED=500 drive verify "$T"
printf 'Offline RC2 script smoke test passed.\n'
