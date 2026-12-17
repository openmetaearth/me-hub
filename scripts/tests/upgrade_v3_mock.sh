#!/usr/bin/env bash
# Offline regression for the gap between checking chain time and committing a proposal.
set -euo pipefail
script=$(dirname "$0")/../upgrade-v3.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export TMPDIR="$work" ME_NODE1_HOME="$work" MED_BIN="$work/med" ME_CHAIN_ID=fixture NODE=tcp://invalid:1
export TX_WAIT_ATTEMPTS=1 UPGRADE_COMMIT_BUFFER_SECONDS=30
export HASH=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
cat > "$MED_BIN" <<'MOCK'
#!/usr/bin/env bash
set -eu
case "$1 $2 ${3:-}" in
  'status '*)
    time=$BLOCK
    if [[ -f $TMPDIR/queried ]]; then time=${TIP:-$BLOCK}; fi
    jq -n --arg t "$time" '{node_info:{network:"fixture"},sync_info:{latest_block_height:"42",latest_block_time:$t,catching_up:false}}' ;;
  'keys show val1') ;;
  'query wupgrade pending-time-upgrade'|'query upgrade plan'|'query upgrade applied') printf '{}\n' ;;
  'query auth module-account') printf '{"account":{"name":"gov","address":"gov-module"}}\n' ;;
  'query gov params')
    touch "$TMPDIR/queried"
    printf '{"params":{"min_deposit":[{"amount":"10000000","denom":"umec"}],"voting_period":"30m0s"}}\n' ;;
  'tx gov submit-proposal')
    jq -er '.messages[0].plan.target_time' "$4" >> "$TMPDIR/sent"
    printf '{"code":0,"txhash":"%s"}\n' "$HASH" ;;
  'query tx '*) printf '{"code":0,"height":"43","txhash":"%s","events":[{"type":"submit_proposal","attributes":[{"key":"proposal_id","value":"63"}]}]}\n' "$HASH" ;;
  'query gov proposal')
    if [[ $END == deposit ]]; then
      printf '{"proposal":{"status":"PROPOSAL_STATUS_DEPOSIT_PERIOD","voting_end_time":null}}\n'
    else
      jq -n --arg end "$END" '{proposal:{status:"PROPOSAL_STATUS_VOTING_PERIOD",voting_end_time:$end}}'
    fi ;;
  *) printf 'unexpected mock call: %s\n' "$*" >&2; exit 1 ;;
esac
MOCK
chmod +x "$MED_BIN"
propose() {
    rm -f "$work/queried"
    bash "$script" propose-by-time v3.0.0.rc4 '2026-12-17 09:40:00 +08:00' > "$work/log" 2>&1
}
reject() {
    if propose; then printf 'unexpected success\n' >&2; exit 1; fi
    grep -Fq "$1" "$work/log"
}
unset TIP
export BLOCK=2026-12-17T01:09:47.319495994Z END=2026-12-17T01:40:05.522553225Z
reject 'commit buffer 30s'
export BLOCK=2026-12-17T01:09:00Z
TIP=2026-12-17T01:10:05.522553225Z reject 'block_time 2026-12-17T01:10:05.522553225Z'
[[ ! -e $work/sent ]]

# On an older chain a slow commit can still produce an unexecutable proposal.
reject "must be after voting_end_time $END"
grep -Fq 'proposal 63 already committed' "$work/log"
END=2026-12-17T01:40:00Z reject 'must be after voting_end_time'
END=2026-12-17T01:39:59.999999999Z propose
grep -Fq 'proposal_id=63' "$work/log"
END=deposit propose
grep -Fq 'awaiting deposits' "$work/log"
[[ $(grep -cx '2026-12-17T01:40:00Z' "$work/sent") == 4 ]]
printf 'Offline upgrade-v3 time proposal tests passed.\n'
