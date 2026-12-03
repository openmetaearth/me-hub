#!/usr/bin/env bash
# Exercise the RC1 -> RC2 height upgrade on an EXISTING private chain.
set -euo pipefail

NAME=v3.0.0.rc2
MED=${MED:-med}
NODE_HOME=${NODE_HOME:-$HOME/.mechain}
NODE=${NODE:-tcp://127.0.0.1:26657}
PROPOSER=${PROPOSER:-global_dao}
KEYRING_BACKEND=${KEYRING_BACKEND:-test}
FEES=${FEES:-200000umec}
WAIT_SECONDS=${WAIT_SECONDS:-1800}
MARKER="$NODE_HOME/data/upgrade-info.json"

usage() {
  cat <<'EOF'
Test the v3.0.0.rc2 height upgrade on an existing RC1 private chain:
  test_upgrade_rc2.sh status                Show chain ID, height and governance parameters
  test_upgrade_rc2.sh preview TARGET        Check preconditions and print proposal JSON (no tx)
  test_upgrade_rc2.sh propose TARGET        Broadcast the proposal and print its committed ID and height
  test_upgrade_rc2.sh vote ID TARGET [KEY ...]  Vote yes for this upgrade from the specified keys
  test_upgrade_rc2.sh check-plan TARGET     After voting ends, check the scheduled plan on chain
  test_upgrade_rc2.sh wait-halt TARGET      Wait for this node's matching upgrade-info.json
  test_upgrade_rc2.sh start-rc2 TARGET --rc1-stopped   Start RC2 in foreground (manual single node only)
  test_upgrade_rc2.sh verify TARGET         Verify applied height, wupgrade version and new blocks

TARGET may be a height or a quoted time, e.g. H="2026-12-03 16:30:00 +08:00".
Time input requires python3. RC1 only supports height plans: preview/propose
estimate a height from up to 20 recent block intervals. The actual upgrade may
be earlier or later. Allow enough time for voting, including a safety margin.
After propose, reuse "$H" with the same NODE_HOME: the committed proposal ID
and height are saved there. On another node use the printed upgrade_height.
Stage the RC2 binary BEFORE proposing. Back up the validator home according to
its normal offline backup procedure. Never run two processes with the same validator key.
For Docker, systemd or Cosmovisor, switch/restart through that supervisor, not start-rc2.
For multiple validators, stage RC2 on each node and coordinate the switch at the same height.

Settings: MED, NODE_HOME, NODE, CHAIN_ID (defaults to local genesis), PROPOSER,
KEYRING_BACKEND, FEES, WAIT_SECONDS. RC2_BIN is required for start-rc2.
The deposit comes from live gov params. Only propose and vote sign transactions.
EOF
}

die() { printf 'error: %s\n' "$*" >&2; exit 1; }
positive() { [[ $1 =~ ^[1-9][0-9]{0,17}$ ]] || die "expected positive integer, got '$1'"; }
q() { "$MED" query "$@" --node "$NODE" --home "$NODE_HOME" -o json; }
status_json() { "$MED" status --node "$NODE" --home "$NODE_HOME" -o json; }
live_tip() {
  local status network h
  status=$(status_json) || return 1
  network=$(jq -er '.node_info.network // .NodeInfo.network' <<<"$status") || return 1
  [[ $network == "$CHAIN_ID" ]] || die "RPC chain '$network' != local chain '$CHAIN_ID'"
  h=$(jq -er '(.sync_info // .SyncInfo) | select(.catching_up == false) | .latest_block_height' <<<"$status") || die 'node is catching up or status is incomplete'
  positive "$h"; jq -c '(.sync_info // .SyncInfo)' <<<"$status"
}
live_height() { live_tip | jq -er '.latest_block_height'; }

# Never set native Plan.Time. Estimate once per preview/submission using block headers,
# not the machine's time zone or its local clock.
estimate_height() {
  local tip=$1 target=$2 period=$3 h first t0 t1
  h=$(jq -er '.latest_block_height' <<<"$tip") || return 1
  first=$((h > 20 ? h - 20 : 1))
  local earliest
  earliest=$(jq -er '.earliest_block_height // "1"' <<<"$tip"); positive "$earliest"
  (( earliest <= first )) || first=$earliest
  (( first < h )) || die 'need at least two available block headers to estimate a height'
  t0=$(q block --type=height "$first" | jq -er --arg h "$first" --arg chain "$CHAIN_ID" '
    .header | select((.height|tostring) == $h and .chain_id == $chain) | .time') || die "cannot read block $first timestamp"
  t1=$(jq -er '.latest_block_time' <<<"$tip") || die 'missing latest block time'
  python3 - "$first" "$h" "$t0" "$t1" "$target" "$period" <<'PY'
import re, sys
from datetime import datetime, timedelta
from decimal import Decimal

first, height = map(int, sys.argv[1:3])
def timestamp(s):
    # Comet uses RFC3339Nano; older Python versions only accept 3 or 6 fraction digits.
    s = re.sub(r'\.(\d+)', lambda m: '.' + (m[1] + '000000')[:6], s)
    dt = datetime.fromisoformat(s.replace('Z', '+00:00'))
    if dt.utcoffset() is None:
        raise ValueError('missing UTC offset')
    return dt

def micros(delta):
    return delta // timedelta(microseconds=1)

try:
    start, tip = map(timestamp, sys.argv[3:5])
    target = datetime.strptime(sys.argv[5], '%Y-%m-%d %H:%M:%S %z')
    span, remaining = micros(tip - start), micros(target - tip)
    if span <= 0 or remaining <= 0:
        raise ValueError('target must be after the latest block time, and sampled block times must advance')
    # gov params can contain protobuf (300s) or Go (5m0s) durations.
    units = {'h': 3600, 'm': 60, 's': 1, 'ms': Decimal('.001'), 'us': Decimal('.000001'), 'µs': Decimal('.000001'), 'ns': Decimal('.000000001')}
    parts = re.findall(r'(\d+(?:\.\d+)?)(ms|us|µs|ns|h|m|s)', sys.argv[6])
    if not parts or ''.join(n + u for n, u in parts) != sys.argv[6]:
        raise ValueError('unrecognized gov voting period: ' + sys.argv[6])
    voting_seconds = sum(Decimal(n) * units[u] for n, u in parts)
    if remaining <= voting_seconds * 1_000_000:
        raise ValueError('target must be later than the end of a full voting period; allow extra margin')
    blocks = (remaining * (height - first) + span - 1) // span
    print(height + blocks)
except ValueError as e:
    sys.exit('error estimating upgrade height: ' + str(e))
PY
}

proposal_json() {
  local tip h authority params deposit plan applied
  tip=$(live_tip) || die 'could not read local RPC status'
  h=$(jq -er '.latest_block_height' <<<"$tip")
  plan=$(q upgrade plan)
  jq -e '(.plan // {}).name // .name // "" | . == ""' <<<"$plan" >/dev/null || die "another upgrade is scheduled: $plan"
  applied=$(q upgrade applied "$NAME")
  jq -e '(.height // "0" | tonumber) == 0' <<<"$applied" >/dev/null || die "$NAME already applied: $applied"
  authority=$(q upgrade authority | jq -er '.address | select(length > 0)')
  params=$(q gov params | jq -e '.params')
  deposit=$(jq -er '.min_deposit | select(length > 0) | map(.amount + .denom) | join(",")' <<<"$params")
  local target_height=$1 period
  period=$(jq -er '.voting_period' <<<"$params")
  if [[ -n $target_time ]]; then
    target_height=$(estimate_height "$tip" "$target_time" "$period") || die 'could not estimate a height; no transaction sent'
    printf 'target_time=%s estimated_height=%s (not a guaranteed time)\n' "$target_time" "$target_height" >&2
  fi
  positive "$target_height"
  (( target_height > h + 1 )) || die "target $target_height is too close to current height $h"
  printf 'chain=%s current=%s target=%s voting_period=%s deposit=%s proposer=%s\n' \
    "$CHAIN_ID" "$h" "$target_height" "$period" "$deposit" "$PROPOSER" >&2
  jq -n --arg name "$NAME" --arg h "$target_height" --arg addr "$authority" --arg deposit "$deposit" \
    '{messages:[{"@type":"/cosmos.upgrade.v1beta1.MsgSoftwareUpgrade",authority:$addr,
      plan:{name:$name,height:$h,info:""}}],metadata:"",deposit:$deposit,title:("Upgrade to " + $name),
      summary:("Local private-chain upgrade drill at height " + $h),expedited:false}'
}

# Check both CheckTx and the committed DeliverTx result. Never guess the latest proposal ID.
committed_tx() {
  local key=$1; shift
  local result hash receipt deadline
  result=$("$MED" tx gov "$@" --from "$key" --home "$NODE_HOME" --node "$NODE" \
    --chain-id "$CHAIN_ID" --keyring-backend "$KEYRING_BACKEND" --fees "$FEES" \
    --gas auto --gas-adjustment 1.5 --broadcast-mode sync -y -o json) || return 1
  jq -e '(.code | tonumber) == 0' <<<"$result" >/dev/null || die "broadcast failed: $result"
  hash=$(jq -er '.txhash | select(length > 0)' <<<"$result") || die 'missing transaction hash'
  printf 'Waiting for tx %s\n' "$hash" >&2
  deadline=$((SECONDS + 120))
  while (( SECONDS < deadline )); do
    if receipt=$(q tx "$hash" 2>/dev/null); then
      jq -e '(.code | tonumber) == 0' <<<"$receipt" >/dev/null || die "committed tx failed: $receipt"
      printf '%s\n' "$receipt"; return 0
    fi
    sleep 1
  done
  die "could not confirm $hash; check tx indexing and query the hash before retrying"
}

marker_matches() {
  [[ -r $MARKER ]] && jq -e --arg name "$NAME" --arg h "$1" \
    '.name == $name and (.height | tostring) == $h' "$MARKER" >/dev/null 2>&1
}

cmd=${1:-help}; shift || true
case "$cmd" in
  help|-h|--help) usage; exit 0 ;;
  preview|propose|check-plan|wait-halt|verify) [[ $# == 1 ]] || die "$cmd takes one quoted time or height" ;;
  start-rc2) [[ $# == 2 && ${2:-} == --rc1-stopped ]] || die 'confirm RC1 exited and use start-rc2 TARGET --rc1-stopped' ;;
  vote) [[ $# -ge 2 ]] || die 'vote requires a proposal ID and the expected target'; positive "$1" ;;
  status) [[ $# == 0 ]] || die 'status takes no arguments' ;;
  *) usage >&2; exit 2 ;;
esac
command -v jq >/dev/null || die 'jq is required'
positive "$WAIT_SECONDS"
genesis_chain=$(jq -er '.chain_id | select(length > 0)' "$NODE_HOME/config/genesis.json")
CHAIN_ID=${CHAIN_ID:-$genesis_chain}
[[ $genesis_chain == "$CHAIN_ID" ]] || die "NODE_HOME belongs to $genesis_chain, not $CHAIN_ID"

target_time=''
if [[ $cmd != status ]]; then
  target=$1; if [[ $cmd == vote ]]; then target=$2; fi
  if [[ $target =~ ^[0-9]+$ ]]; then
    positive "$target"
  else
    time_format='^[0-9]{4}-[0-9]{2}-[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2} [+-][0-9]{2}:[0-9]{2}$'
    [[ $target =~ $time_format ]] || die 'expected a height or a quoted time like "2026-12-03 16:30:00 +08:00"'
    target_time=$target
    state="$NODE_HOME/$NAME-drill.json"
    case "$cmd" in
      preview|propose) command -v python3 >/dev/null || die 'python3 is required to estimate a height' ;;
      *)
        [[ -r $state ]] || die 'no local submission receipt; pass the numeric upgrade_height from propose on the submitting node'
        saved=$(jq -ec --arg chain "$CHAIN_ID" --arg t "$target_time" 'select(.chain_id == $chain and .target_time == $t)' "$state") || die 'time or chain differs from the saved submission; check the target or use the submitted height'
        height=$(jq -er '.height' <<<"$saved"); positive "$height"
        if [[ $cmd == vote ]]; then
          [[ $(jq -er '.proposal_id' <<<"$saved") == "$1" ]] || die 'proposal ID differs from the saved submission'
          set -- "$1" "$height" "${@:3}"
        else
          set -- "$height" "${@:2}"
        fi ;;
    esac
  fi
fi

case "$cmd" in
  status)
    h=$(live_height); printf 'chain=%s height=%s home=%s\n' "$CHAIN_ID" "$h" "$NODE_HOME"
    q gov params | jq '.params | {voting_period,min_deposit}'
    q upgrade plan ;;
  preview) proposal_json "$1" ;;
  propose)
    tmp=$(mktemp -d); trap 'rm -f "$tmp/proposal.json"; rmdir "$tmp"' EXIT
    proposal_json "$1" > "$tmp/proposal.json"
    receipt=$(committed_tx "$PROPOSER" submit-proposal "$tmp/proposal.json")
    id=$(jq -er '[.events[]?, .logs[]?.events[]?] | map(select(.type == "submit_proposal") |
      .attributes[]? | select(.key == "proposal_id") | .value) | unique | select(length == 1) | .[0]' <<<"$receipt") || die 'no unique proposal_id in committed transaction'
    positive "$id"
    height=$(jq -er '.messages[0].plan.height' "$tmp/proposal.json")
    printf 'proposal_id=%s upgrade_height=%s\n' "$id" "$height"
    if [[ -n $target_time ]]; then
      receipt_file=$(mktemp "$state.XXXXXX")
      jq -n --arg chain "$CHAIN_ID" --arg t "$target_time" --arg id "$id" --arg h "$height" \
        '{chain_id:$chain,target_time:$t,proposal_id:$id,height:$h}' > "$receipt_file"
      mv "$receipt_file" "$state"
    fi ;;
  vote)
    live_height >/dev/null
    id=$1; target=$2; shift 2; [[ $# -gt 0 ]] || set -- "$PROPOSER"
    p=$(q gov proposal "$id")
    jq -e --arg name "$NAME" --arg h "$target" '(.proposal // .) | .status == "PROPOSAL_STATUS_VOTING_PERIOD" and
      (.messages | length == 1 and (.[0] |
        (."@type" // .type) == "/cosmos.upgrade.v1beta1.MsgSoftwareUpgrade" and
        ((.value // .).plan | .name == $name and (.height | tostring) == $h and (.info // "") == "")))' \
      <<<"$p" >/dev/null || die "proposal $id is not the expected $NAME upgrade at $target in voting period"
    for key in "$@"; do
      committed_tx "$key" vote "$id" yes >/dev/null
      printf 'Committed yes vote: proposal=%s key=%s\n' "$id" "$key"
    done ;;
  check-plan)
    live_height >/dev/null
    plan=$(q upgrade plan)
    jq -e --arg name "$NAME" --arg h "$1" '(.plan // .) | .name == $name and (.height | tostring) == $h' \
      <<<"$plan" >/dev/null || die "expected $NAME at height $1, found: $plan (has voting ended and passed?)"
    printf 'Scheduled: %s at height %s\n' "$NAME" "$1" ;;
  wait-halt)
    deadline=$((SECONDS + WAIT_SECONDS))
    until marker_matches "$1"; do
      (( SECONDS < deadline )) || die "no $NAME marker for height $1 in $MARKER; check proposal status, upgrade plan and validator logs"
      sleep 2
    done
    printf 'Found %s at height %s in %s. Confirm the old process has exited before starting RC2.\n' "$NAME" "$1" "$MARKER" ;;
  start-rc2)
    marker_matches "$1" || die "missing or mismatched $MARKER; do not switch binaries"
    [[ -n ${RC2_BIN:-} && -x $RC2_BIN && -f $RC2_BIN ]] || die 'set RC2_BIN to the prepared RC2 executable'
    command -v "$MED" >/dev/null || die 'MED is required to check RPC status'
    if status_json >/dev/null 2>&1; then die 'RPC is still responding; use the existing supervisor or wait for RC1 to stop'; fi
    exec "$RC2_BIN" start --home "$NODE_HOME" ;;
  verify)
    deadline=$((SECONDS + WAIT_SECONDS))
    while :; do
      if h=$(live_height) && (( h > $1 )); then break; fi
      (( SECONDS < deadline )) || die "chain has not resumed past height $1"
      sleep 2
    done
    applied=$(q upgrade applied "$NAME")
    jq -e --arg h "$1" '(.height | tostring) == $h' <<<"$applied" >/dev/null || die "wrong applied height: $applied"
    versions=$(q upgrade module-versions wupgrade)
    jq -e 'any((.module_versions // .moduleVersions)[]; .name == "wupgrade" and (.version | tonumber) >= 1)' \
      <<<"$versions" >/dev/null || die "wupgrade was not initialized: $versions"
    printf 'PASS: chain=%s upgrade=%s applied=%s latest=%s wupgrade initialized\n' "$CHAIN_ID" "$NAME" "$1" "$h" ;;
esac
