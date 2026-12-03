#!/usr/bin/env bash
# Offline: substitute every med invocation, including tx. No RPC, Docker or real keys.
set -euo pipefail
script=$(dirname "$0")/../test_time_upgrade.sh
work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
export NODE_HOME="$work/home" MED="$work/med" NODE=tcp://invalid:1 CHAIN_ID=fixture PROPOSER=test WAIT_SECONDS=1
export TRACK="$work/tx" PROPOSAL="$work/submitted.json"
mkdir -p "$NODE_HOME/config" "$NODE_HOME/data"
printf '%s\n' '{"chain_id":"fixture"}' > "$NODE_HOME/config/genesis.json"
cat > "$MED" <<'MOCK'
#!/usr/bin/env bash
set -eu
case "$1 $2 ${3:-}" in
  'status '*) printf '%s\n' '{"node_info":{"network":"fixture"},"sync_info":{"catching_up":false,"latest_block_height":"105","latest_block_time":"2030-06-01T07:30:00Z"}}' ;;
  'query wupgrade pending-time-upgrade') if [[ ${PENDING:-0} == 1 ]]; then jq '{plan:.messages[0].plan}' "$PROPOSAL"; else printf '{}\n'; fi ;;
  'query upgrade plan') if [[ ${NATIVE:-0} == 1 ]]; then printf '{"plan":{"name":"other"}}\n'; else printf '{"plan":null}\n'; fi ;;
  'query upgrade applied') jq -n --arg h "${APPLIED:-0}" '{height:$h}' ;;
  'query upgrade authority') printf '{"address":"gov-module"}\n' ;;
  'query gov params') printf '{"params":{"voting_period":"5m0s","min_deposit":[{"denom":"umec","amount":"123"}]}}\n' ;;
  'tx gov submit-proposal') cp "$4" "$PROPOSAL"; printf 'propose\n' >> "$TRACK"; printf '{"code":0,"txhash":"fixture"}\n' ;;
  'tx gov vote') printf 'vote\n' >> "$TRACK"; printf '{"code":0,"txhash":"fixture"}\n' ;;
  'query tx fixture') printf '{"code":0,"events":[{"type":"submit_proposal","attributes":[{"key":"proposal_id","value":"7"}]}]}\n' ;;
  'query gov proposal') jq '.messages[0] as $m | {proposal:{status:"PROPOSAL_STATUS_VOTING_PERIOD",messages:[{type:$m."@type",value:($m|del(."@type"))}]}}' "$PROPOSAL" ;;
  'query block --type=height') case $4 in 100) t='2030-06-01T08:29:59.999999999Z' ;; 101) t='2030-06-01T08:30:00Z' ;; *) exit 1 ;; esac
    jq -n --arg h "$4" --arg t "$t" '{header:{chain_id:"fixture",height:$h,time:$t}}' ;;
  'query block-results 101') jq -n --arg n "${EVENT_NAME:-new-release}" '{finalize_block_events:[{type:"time_upgrade_resolved",attributes:[{key:"name",value:$n},{key:"height",value:"102"}]}]}' ;;
  *) printf 'unexpected mock med call: %s\n' "$*" >&2; exit 1 ;;
esac
MOCK
chmod +x "$MED"
run() { bash "$script" "$@"; }
reject() { if "$@"; then printf 'unexpected success: %s\n' "$*" >&2; exit 1; fi; }
unset NATIVE APPLIED PENDING EVENT_NAME
n=new-release; t='2030-06-01 16:30:00 +08:00'
run preview "$n" "$t" | jq -e '.messages == [{"@type":"/metaearth.wupgrade.MsgScheduleTimeUpgrade",authority:"gov-module",plan:{name:"new-release",target_time:"2030-06-01T08:30:00Z",info:""}}] and .deposit=="123umec"' >/dev/null
reject run propose "$n" '2030-06-01 15:35:00 +08:00'
reject run propose "$n" '2030-06-01 16:30:00'
NATIVE=1 reject run propose "$n" "$t"
APPLIED=102 reject run propose "$n" "$t"
[[ ! -f $TRACK ]]
[[ $(run propose "$n" "$t") == 'proposal_id=7 name=new-release target_utc=2030-06-01T08:30:00Z' ]]
PENDING=1 reject run propose "$n" "$t"
reject run vote 7 "$n" '2030-06-01 16:30:01 +08:00'
run vote 7 "$n" "$t" val1 val2
[[ $(<"$TRACK") == $'propose\nvote\nvote' ]]
PENDING=1 run pending "$n" "$t"
printf '{"name":"new-release","height":102}\n' > "$NODE_HOME/data/upgrade-info.json"
run wait-halt "$n"
APPLIED=102 run verify "$n" "$t"
APPLIED=102 reject run verify "$n" '2030-06-01 16:30:01 +08:00'
EVENT_NAME=other APPLIED=102 reject run verify "$n" "$t"
printf 'Offline time-upgrade tests passed.\n'
