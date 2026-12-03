#!/usr/bin/env bash
# Exercise x/wupgrade on an existing RC2-or-later private chain. Never manage the nodes.
set -euo pipefail
usage() {
  cat <<'EOF'
Usage: bash scripts/test_time_upgrade.sh COMMAND [arguments]
  status                       Show chain time, pending time plan and native height plan
  preview NAME TIME            Print proposal JSON; no transaction
  propose NAME TIME            Submit time proposal and print its committed proposal_id
  vote ID NAME TIME [KEY ...]   Vote yes for this exact proposal (default key: PROPOSER)
  pending NAME TIME            After the vote passes, check the plan before it resolves
  wait-halt NAME               Wait for this node's matching upgrade-info.json
  verify NAME TIME             After restart, prove the time crossing, H+1 upgrade and new blocks

TIME is a single quoted argument: "YYYY-MM-DD HH:MM:SS +08:00" (use your UTC offset).
Choose a future block time comfortably beyond the voting period. NAME must match a new
handler in the next binary, not one registered in the current binary. Stage that binary
on every validator first; switch via the existing supervisor only at the upgrade halt.
Only propose/vote broadcast transactions. Requires Bash, python3, jq and an RC2+ med CLI.
Settings: MED, NODE, NODE_HOME, CHAIN_ID, PROPOSER, KEYRING_BACKEND, FEES, WAIT_SECONDS.
EOF
}
die() { printf 'error: %s\n' "$*" >&2; exit 1; }
cmd=${1:-help}; shift || true
case "$cmd" in
  help|-h|--help) usage; exit 0 ;;
  status) [[ $# == 0 ]] || die 'status takes no arguments' ;;
  preview|propose|pending|verify) [[ $# == 2 ]] || die "$cmd requires NAME and quoted TIME" ;;
  vote) [[ $# -ge 3 && $1 =~ ^[1-9][0-9]*$ ]] || die 'vote requires ID NAME TIME [KEY ...]'; id=$1; shift ;;
  wait-halt) [[ $# == 1 ]] || die 'wait-halt requires NAME' ;;
  *) usage >&2; exit 2 ;;
esac
MED=${MED:-med}; NODE=${NODE:-tcp://127.0.0.1:26657}; NODE_HOME=${NODE_HOME:-$HOME/.mechain}
PROPOSER=${PROPOSER:-global_dao}; KEYRING_BACKEND=${KEYRING_BACKEND:-test}; FEES=${FEES:-200000umec}
WAIT_SECONDS=${WAIT_SECONDS:-1800}; [[ $WAIT_SECONDS =~ ^[1-9][0-9]{0,7}$ ]] || die 'invalid WAIT_SECONDS'
msg_type=/metaearth.wupgrade.MsgScheduleTimeUpgrade
q() { "$MED" query "$@" --node "$NODE" --home "$NODE_HOME" -o json; }
pending_plan() { q wupgrade pending-time-upgrade; }
genesis_chain=$(jq -er '.chain_id | select(length > 0)' "$NODE_HOME/config/genesis.json")
CHAIN_ID=${CHAIN_ID:-$genesis_chain}; [[ $CHAIN_ID == "$genesis_chain" ]] || die 'CHAIN_ID differs from local genesis'
tip() {
  "$MED" status --node "$NODE" --home "$NODE_HOME" -o json | jq -ce --arg chain "$CHAIN_ID" '
    select((.node_info // .NodeInfo).network == $chain) | (.sync_info // .SyncInfo) |
    select(.catching_up == false and (.latest_block_height|tonumber) > 0 and .latest_block_time != null)'
}

# Compare chain timestamps, not wall time. Input targets have whole-second precision;
# truncating a block timestamp to microseconds preserves comparisons against such targets.
time_check() {
  python3 - "$@" <<'PY'
from datetime import datetime, timezone, timedelta
from decimal import Decimal
import re, sys

def stamp(s):
    s = re.sub(r'\.(\d+)', lambda m: '.' + (m[1]+'000000')[:6], s)
    dt = datetime.fromisoformat(s.replace('Z', '+00:00'))
    if dt.tzinfo is None:
        raise ValueError('block timestamp has no UTC offset')
    return dt

try:
    op, raw, *args = sys.argv[1:]
    if not re.fullmatch(r'\d{4}-\d\d-\d\d \d\d:\d\d:\d\d [+-]\d\d:\d\d', raw):
        raise ValueError('use a quoted time such as "2030-06-01 16:30:00 +08:00"')
    target = datetime.strptime(raw, '%Y-%m-%d %H:%M:%S %z').astimezone(timezone.utc)
    if op == 'lead':
        # SDK CLI uses either Go durations (5m0s) or protobuf durations (300s).
        parts = re.findall(r'(\d+(?:\.\d+)?)(ms|us|µs|ns|h|m|s)', args[1])
        if not parts or ''.join(n+u for n,u in parts) != args[1]:
            raise ValueError('invalid voting period: ' + args[1])
        units = {'h':3600,'m':60,'s':1,'ms':Decimal('.001'),'us':Decimal('.000001'),'µs':Decimal('.000001'),'ns':Decimal('.000000001')}
        vote_us = sum(Decimal(n)*units[u] for n,u in parts) * 1000000
        if (target - stamp(args[0])) // timedelta(microseconds=1) <= vote_us:
            raise ValueError('choose a target beyond the full voting period plus time to commit the proposal')
    elif op == 'crossing' and not stamp(args[0]) < target <= stamp(args[1]):
        raise ValueError('expected block_time(H-1) < target_time <= block_time(H)')
    print(target.isoformat().replace('+00:00','Z'))
except (ValueError, OverflowError) as e:
    sys.exit('error: ' + str(e))
PY
}
if [[ $cmd != status ]]; then
  name=$1; shift
  [[ $name =~ ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$ ]] || die 'invalid upgrade name'
  case "$name" in v3.0.0|v3.0.0.rc2|enable-time-upgrades) die "$name is already a handler in RC2; use the next binary's new handler name" ;; esac
  if [[ $cmd != wait-halt ]]; then raw=$1; shift; utc=$(time_check utc "$raw"); fi
fi

proposal() {
  local sync params authority deposit period applied
  sync=$(tip) || die 'RPC unavailable, wrong chain or node catching up'
  pending_plan | jq -e 'type == "object" and .plan == null' >/dev/null || die 'pending time plan exists or wupgrade query failed'
  q upgrade plan | jq -e 'type == "object" and .plan == null and .name == null' >/dev/null || die 'native plan exists or upgrade query failed'
  applied=$(q upgrade applied "$name"); jq -e '(.height // 0 | tonumber) == 0' <<<"$applied" >/dev/null || die "$name was already applied"
  authority=$(q upgrade authority | jq -er '.address | select(length > 0)')
  params=$(q gov params | jq -ce '.params'); period=$(jq -er '.voting_period' <<<"$params")
  time_check lead "$raw" "$(jq -er '.latest_block_time' <<<"$sync")" "$period" >/dev/null
  deposit=$(jq -er '.min_deposit | select(length > 0) | map(.amount + .denom) | join(",")' <<<"$params")
  printf 'chain=%s name=%s target_utc=%s voting_period=%s deposit=%s\n' "$CHAIN_ID" "$name" "$utc" "$period" "$deposit" >&2
  jq -n --arg type "$msg_type" --arg a "$authority" --arg n "$name" --arg t "$utc" --arg d "$deposit" \
    '{messages:[{"@type":$type,authority:$a,plan:{name:$n,target_time:$t,info:""}}],deposit:$d,metadata:"",expedited:false,
      title:("Time upgrade to "+$n),summary:("Trigger "+$n+" after the chain reaches "+$t)}'
}

# A successful sync broadcast only passed CheckTx. Confirm execution by the same hash.
tx() {
  local key=$1 response hash receipt until_s; shift
  response=$("$MED" tx gov "$@" --from "$key" --home "$NODE_HOME" --node "$NODE" --chain-id "$CHAIN_ID" \
    --keyring-backend "$KEYRING_BACKEND" --fees "$FEES" --gas auto --gas-adjustment 1.5 --broadcast-mode sync -y -o json) || return 1
  hash=$(jq -er 'select((.code|tonumber)==0) | .txhash | select(length>0)' <<<"$response") || die "broadcast failed: $response"
  printf 'Broadcast tx %s\n' "$hash" >&2
  until_s=$((SECONDS+120))
  while (( SECONDS < until_s )); do
    if receipt=$(q tx "$hash" 2>/dev/null); then
      jq -e '(.code|tonumber)==0' <<<"$receipt" >/dev/null || die "committed tx failed: $receipt"
      printf '%s\n' "$receipt"; return 0
    fi
    sleep 1
  done
  die "cannot confirm $hash; query this hash before retrying"
}
block_time() {
  q block --type=height "$1" | jq -er --arg h "$1" --arg c "$CHAIN_ID" '.header | select(.chain_id==$c and (.height|tostring)==$h) | .time'
}
case "$cmd" in
  status)
    tip; pending_plan; q upgrade plan ;;
  preview) proposal ;;
  propose)
    dir=$(mktemp -d); trap 'rm -f "$dir/proposal.json"; rmdir "$dir"' EXIT
    proposal > "$dir/proposal.json"
    receipt=$(tx "$PROPOSER" submit-proposal "$dir/proposal.json")
    id=$(jq -er '[.events[]?, .logs[]?.events[]?] | map(select(.type=="submit_proposal") | .attributes[] |
      select(.key=="proposal_id") | .value) | unique | select(length==1) | .[0] | select(test("^[1-9][0-9]*$"))' <<<"$receipt") || die 'no unique proposal_id in committed tx'
    printf 'proposal_id=%s name=%s target_utc=%s\n' "$id" "$name" "$utc" ;;
  vote)
    tip >/dev/null || die 'cannot confirm chain identity and sync status'
    authority=$(q upgrade authority | jq -er '.address | select(length>0)')
    q gov proposal "$id" | jq -e --arg n "$name" --arg t "$utc" --arg a "$authority" --arg type "$msg_type" '
      (.proposal // .) | .status=="PROPOSAL_STATUS_VOTING_PERIOD" and (.messages|length)==1 and
      (.messages[0] | (."@type" // .type)==$type and ((.value // .) | .authority==$a and
        .plan.name==$n and .plan.target_time==$t and (.plan.info // "")==""))' >/dev/null || die "proposal $id does not match the expected time upgrade in voting period"
    [[ $# -gt 0 ]] || set -- "$PROPOSER"
    for key in "$@"; do tx "$key" vote "$id" yes >/dev/null; printf 'Committed yes vote: %s\n' "$key"; done ;;
  pending)
    tip >/dev/null
    result=$(pending_plan)
    jq -e --arg n "$name" --arg t "$utc" '.plan.name==$n and .plan.target_time==$t' <<<"$result" >/dev/null || die "not pending: $result (check gov status, resolved height plan or applied height)"
    printf 'Pending: %s at %s (height not yet assigned)\n' "$name" "$utc" ;;
  wait-halt)
    marker="$NODE_HOME/data/upgrade-info.json"; deadline=$((SECONDS+WAIT_SECONDS))
    until [[ -s $marker ]] && height=$(jq -er --arg n "$name" 'select(.name==$n) | .height|tostring|select(test("^[1-9][0-9]*$"))' "$marker" 2>/dev/null); do
      (( SECONDS < deadline )) || die "no marker for $name in $marker; check proposal, plans and validator logs"; sleep 2
    done
    printf 'Node marker: %s at height %s. Confirm old process stopped before switching binaries.\n' "$name" "$height" ;;
  verify)
    sync=$(tip) || die 'wait for the upgraded node to resume and finish syncing'
    applied=$(q upgrade applied "$name" | jq -er '.height|tostring|select(test("^[1-9][0-9]{0,17}$"))') || die "$name not applied"
    latest=$(jq -er '.latest_block_height' <<<"$sync")
    (( latest > applied && applied > 2 )) || die "need blocks beyond applied height $applied; latest=$latest"
    trigger=$((applied-1)); prev=$(block_time "$((trigger-1))"); at=$(block_time "$trigger")
    time_check crossing "$raw" "$prev" "$at" >/dev/null
    q block-results "$trigger" | jq -e --arg n "$name" --arg h "$applied" 'any(.finalize_block_events[]?;
      .type=="time_upgrade_resolved" and (.attributes | from_entries | .name==$n and .height==$h))' >/dev/null || die "missing time_upgrade_resolved for $name at $trigger; verify needs retained block results"
    printf 'PASS %s: target=%s trigger=%s (%s) applied=%s latest=%s\n' "$name" "$utc" "$trigger" "$at" "$applied" "$latest" ;;
esac
