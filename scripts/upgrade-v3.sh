#!/usr/bin/env bash
# Standalone Cosmos SDK v0.50 upgrade helper. Node home is relative to the caller's cwd.
set -euo pipefail

MED_BIN=${MED_BIN:-med}
NODE=${NODE:-http://118.175.0.230:26657}
ME_NODE1_HOME=${ME_NODE1_HOME:-./node1}
KEYRING_BACKEND_NAME=${KEYRING_BACKEND_NAME:-test}
ME_CHAIN_ID=${ME_CHAIN_ID:-}
GOV_FEES=${GOV_FEES:-20000umec}
VOTE_FEES=${VOTE_FEES:-20000umec}
UNJAIL_FEES=${UNJAIL_FEES:-20000umec}
GAS=${GAS:-auto}
GAS_ADJUSTMENT=${GAS_ADJUSTMENT:-1.5}
VOTE_OPTION=${VOTE_OPTION:-yes}
TX_WAIT_ATTEMPTS=${TX_WAIT_ATTEMPTS:-60}
TX_WAIT_INTERVAL=${TX_WAIT_INTERVAL:-2}
HUB_VAL_KEYS=(val{1..24})

usage() {
    printf '%s\n' \
        'Usage: bash upgrade-v3.sh <command> [arguments]' \
        '  draft           <version> <height>  Write a height-based proposal.json without broadcasting.' \
        '  propose         <version> <height>  Submit the height-based proposal from val1.' \
        '  draft-by-time   <version> <time>    Write a wupgrade proposal.json without broadcasting.' \
        '  propose-by-time <version> <time>    Submit the wupgrade proposal from val1.' \
        '  vote   <proposal-id>               Vote sequentially with val1-val24 (VOTE_OPTION defaults to yes).' \
        '  unjail <key-name>                  Send one unjail transaction.' \
        'Time examples: "2030-06-01 16:30:00 +08:00" or "2030-06-01T08:30:00Z" (whole seconds).' \
        'Time commands need Python 3.7+ and a chain with wupgrade enabled (RC2 or later).' \
        "Use the next binary's handler name; stage that binary before the target, but do not switch early." \
        'Set MED_BIN, NODE, ME_NODE1_HOME or KEYRING_BACKEND_NAME to override the defaults.' \
        'ME_CHAIN_ID, if set, must match the RPC chain. GOV_DEPOSIT defaults to the on-chain min_deposit.' \
        'Optional: UPGRADE_INFO (JSON object), GOV_FEES, VOTE_FEES, UNJAIL_FEES, GAS, GAS_ADJUSTMENT.' \
        'Choose an upgrade height or time AFTER voting ends, with time for validators to deploy. No automatic rebroadcast.'
}

fail() { printf 'ERROR: %s\n' "$*" >&2; exit 1; }
positive_integer() { [[ $1 =~ ^[1-9][0-9]*$ && ${#1} -le 15 ]] || fail "invalid $2: $1"; }
query() { "$MED_BIN" query "$@" --node "$NODE" --home "$ME_NODE1_HOME" --chain-id "$ME_CHAIN_ID" -o json; }
require_key() {
    "$MED_BIN" keys show "$1" --address --home "$ME_NODE1_HOME" --keyring-backend "$KEYRING_BACKEND_NAME" >/dev/null || fail "key unavailable: $1"
}

prepare() {
    local status chain
    command -v "$MED_BIN" >/dev/null || fail "command not found: $MED_BIN"
    command -v jq >/dev/null || fail 'jq is required'
    [[ -d $ME_NODE1_HOME ]] || fail "node home does not exist: $ME_NODE1_HOME"
    positive_integer "$TX_WAIT_ATTEMPTS" TX_WAIT_ATTEMPTS
    [[ $TX_WAIT_INTERVAL =~ ^[0-9]+$ ]] || fail 'TX_WAIT_INTERVAL must be a non-negative integer'
    status=$("$MED_BIN" status --node "$NODE" --home "$ME_NODE1_HOME")
    chain=$(jq -er '(.NodeInfo.network // .node_info.network) | select(type == "string" and length > 0)' <<< "$status")
    [[ -z $ME_CHAIN_ID || $ME_CHAIN_ID == "$chain" ]] || fail "chain ID mismatch: configured=$ME_CHAIN_ID RPC=$chain"
    ME_CHAIN_ID=$chain
    CURRENT_HEIGHT=$(jq -er '(.SyncInfo.latest_block_height // .sync_info.latest_block_height) | tostring' <<< "$status")
    positive_integer "$CURRENT_HEIGHT" 'RPC height'
    case $1 in
        draft-by-time|propose-by-time)
            command -v python3 >/dev/null || fail 'python3 is required for time upgrades'
            CURRENT_BLOCK_TIME=$(jq -er '(.SyncInfo // .sync_info) | select(.catching_up == false) |
                .latest_block_time | select(type == "string" and length > 0)' <<< "$status") || fail 'RPC node is catching up or did not report block time'
            ;;
    esac
    RESULT_DIR=$(mktemp -d "${TMPDIR:-/tmp}/me-hub-upgrade-v3.XXXXXX")
    printf 'RPC=%s chain=%s home=%s\nResults: %s\n' "$NODE" "$ME_CHAIN_ID" "$ME_NODE1_HOME" "$RESULT_DIR"
}

proposal_deposit() {
    query gov params > "$RESULT_DIR/gov-params.json" || fail 'cannot query governance parameters'
    if [[ -n ${GOV_DEPOSIT:-} ]]; then
        printf '%s\n' "$GOV_DEPOSIT"
    else
        jq -er '(.params.min_deposit // .params.minDeposit) | select(type == "array" and length > 0) |
            map(.amount + .denom) | join(",")' "$RESULT_DIR/gov-params.json" || fail 'cannot read the minimum governance deposit'
    fi
}

proposal_info() {
    local info=${UPGRADE_INFO:-'{}'}
    jq -ces 'select(length == 1) | .[0] | select(type == "object")' <<< "$info" || fail 'UPGRADE_INFO must be one JSON object'
}

# The proposer pays the deposit; the embedded x/upgrade message is authorized by x/gov, not val1.
draft() {
    local version=$1 height=$2 authority deposit info
    ((height > CURRENT_HEIGHT)) || fail "upgrade height $height must be above current height $CURRENT_HEIGHT"
    query auth module-account gov > "$RESULT_DIR/gov-account.json"
    # v2 CLI: {"account":{"type":"...ModuleAccount","value":{"name":"gov","address":"me1..."}}}
    # v3 proto JSON nests the address under base_account or baseAccount.
    authority=$(jq -er '(.account.value // .account // .) | select(.name == "gov") |
        (.address // .base_account.address // .baseAccount.address) |
        select(type == "string" and length > 0)' "$RESULT_DIR/gov-account.json") || fail 'cannot read the gov module address'
    deposit=$(proposal_deposit)
    info=$(proposal_info)
    jq -n --arg version "$version" --arg height "$height" --arg authority "$authority" --arg info "$info" --arg deposit "$deposit" '{
        messages: [{"@type": "/cosmos.upgrade.v1beta1.MsgSoftwareUpgrade", authority: $authority,
                    plan: {name: $version, height: $height, info: $info}}],
        metadata: "", deposit: $deposit, title: ("Upgrade to " + $version),
        summary: ("Upgrade ME-Hub to " + $version + " at height " + $height), expedited: false
    }' > "$RESULT_DIR/proposal.json"
    printf 'Plan=%s current_height=%s upgrade_height=%s deposit=%s\nProposal: %s/proposal.json\n' "$version" "$CURRENT_HEIGHT" "$height" "$deposit" "$RESULT_DIR"
    jq -r '"Voting period: \(.params.voting_period // .params.votingPeriod // "unknown"). Allow time for voting AND deployment."' "$RESULT_DIR/gov-params.json"
}

# Normalize to UTC and compare with block time, not this machine's clock. Both
# protobuf durations (300s) and Go durations (5m0s) may appear in CLI output.
upgrade_target_utc() {
    python3 -I - "$1" "$CURRENT_BLOCK_TIME" "$2" <<'PY'
from datetime import datetime, timezone
from decimal import Decimal
import re
import sys

try:
    raw, block_time, period = sys.argv[1:]
    offset = r'[+-](?:[01][0-9]|2[0-3]):[0-5][0-9]'
    match = re.fullmatch(r'(\d{4}-\d\d-\d\d)[T ](\d\d:\d\d:\d\d) ?(Z|' + offset + ')', raw)
    if match is None:
        raise ValueError('use a whole-second time with explicit timezone, e.g. "2030-06-01 16:30:00 +08:00"')
    target = datetime.fromisoformat('T'.join(match.group(1, 2)) + match[3].replace('Z', '+00:00'))
    utc = target.astimezone(timezone.utc)

    # Parse fractional block seconds separately so a nanosecond near the cutoff isn't lost.
    block = re.fullmatch(r'(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)(\.\d{1,9})?(Z|' + offset + ')', block_time)
    if block is None:
        raise ValueError('invalid RPC block time: ' + block_time)
    block_seconds = datetime.fromisoformat(block[1] + block[3].replace('Z', '+00:00'))
    delta = utc - block_seconds
    lead = Decimal(delta.days * 86400 + delta.seconds) - Decimal(block[2] or '0')

    units = {'h': 3600, 'm': 60, 's': 1, 'ms': Decimal('.001'), 'us': Decimal('.000001'),
             'µs': Decimal('.000001'), 'μs': Decimal('.000001'), 'ns': Decimal('.000000001')}
    parts = re.findall(r'(\d+(?:\.\d+)?)(ms|us|µs|μs|ns|h|m|s)', period)
    if not parts or ''.join(n + u for n, u in parts) != period:
        raise ValueError('invalid voting period: ' + period)
    voting_seconds = sum(Decimal(n) * units[u] for n, u in parts)
    if voting_seconds <= 0 or lead <= voting_seconds:
        raise ValueError('choose a target beyond the full voting period, with time for the proposal to commit')
    print(utc.isoformat().replace('+00:00', 'Z'))
except (ValueError, OverflowError) as error:
    sys.exit('ERROR: ' + str(error))
PY
}

# This med build registers `query wupgrade pending`. An unknown subcommand is
# parsed by the parent, which does not accept --node. Empty height plans and
# unknown applied names are errors on this CLI, not empty JSON documents.
draft-by-time() {
    local version=$1 raw_time=$2 authority deposit period target info
    query wupgrade pending > "$RESULT_DIR/pending-time-upgrade.json" || fail 'cannot query wupgrade pending; the chain and med CLI must support it'
    jq -e 'type == "object" and .plan == null' "$RESULT_DIR/pending-time-upgrade.json" >/dev/null || fail 'pending time plan exists or its response is invalid'
    if query upgrade plan > "$RESULT_DIR/upgrade-plan.json" 2>"$RESULT_DIR/upgrade-plan.err"; then
        jq -e 'type == "object" and .plan == null and .name == null' "$RESULT_DIR/upgrade-plan.json" >/dev/null || fail 'pending height plan exists or its response is invalid'
    elif ! grep -q 'no upgrade scheduled' "$RESULT_DIR/upgrade-plan.err"; then
        fail "cannot query the height upgrade plan; see $RESULT_DIR/upgrade-plan.err"
    fi
    if query upgrade applied "$version" > "$RESULT_DIR/applied-plan.json" 2>"$RESULT_DIR/applied-plan.err"; then
        jq -e 'type == "object" and ((.height // 0) | tonumber) == 0' "$RESULT_DIR/applied-plan.json" >/dev/null || fail "upgrade $version was already applied or its response is invalid"
    elif ! grep -q 'no upgrade found' "$RESULT_DIR/applied-plan.err"; then
        fail "cannot query the applied upgrade height; see $RESULT_DIR/applied-plan.err"
    fi
    query auth module-account gov > "$RESULT_DIR/gov-account.json"
    # Same address the height proposal uses. This med has no `query upgrade authority`.
    authority=$(jq -er '(.account.value // .account // .) | select(.name == "gov") |
        (.address // .base_account.address // .baseAccount.address) |
        select(type == "string" and length > 0)' "$RESULT_DIR/gov-account.json") || fail 'cannot read the gov module address'
    deposit=$(proposal_deposit)
    period=$(jq -er '(.params.voting_period // .params.votingPeriod) | select(type == "string" and length > 0)' "$RESULT_DIR/gov-params.json") || fail 'cannot read the governance voting period'
    target=$(upgrade_target_utc "$raw_time" "$period")
    info=$(proposal_info)
    jq -n --arg version "$version" --arg target "$target" --arg authority "$authority" --arg info "$info" --arg deposit "$deposit" '{
        messages: [{"@type": "/metaearth.wupgrade.MsgScheduleTimeUpgrade", authority: $authority,
                    plan: {name: $version, target_time: $target, info: $info}}],
        metadata: "", deposit: $deposit, title: ("Upgrade to " + $version),
        summary: ("Schedule " + $version + " for the block after chain time reaches " + $target), expedited: false
    }' > "$RESULT_DIR/proposal.json"
    printf 'Plan=%s block_time=%s target_utc=%s voting_period=%s deposit=%s\nProposal: %s/proposal.json\n' "$version" "$CURRENT_BLOCK_TIME" "$target" "$period" "$deposit" "$RESULT_DIR"
}

# Broadcast once. Only retry the read-only query by hash, not the transaction.
broadcast() {
    local signer=$1 fees=$2 label=$3 hash attempt response
    shift 3
    response="$RESULT_DIR/$label-broadcast.json"
    printf 'Broadcasting %s with %s\n' "$label" "$signer"
    "$MED_BIN" tx "$@" --from "$signer" --node "$NODE" --chain-id "$ME_CHAIN_ID" --home "$ME_NODE1_HOME" \
        --keyring-backend "$KEYRING_BACKEND_NAME" --fees "$fees" --gas "$GAS" --gas-adjustment "$GAS_ADJUSTMENT" \
        --broadcast-mode sync --yes -o json > "$response" || fail "broadcast failed or outcome unknown; inspect $response before retrying"
    hash=$(jq -er '(.tx_response // .) | select((.code | tonumber) == 0) | .txhash | select(test("^[0-9A-Fa-f]{64}$"))' "$response") || {
        jq . "$response" >&2 || true; fail "CheckTx failed or response invalid: $response";
    }
    printf 'txhash=%s\n' "$hash"
    COMMITTED_TX="$RESULT_DIR/$label-committed.json"
    for ((attempt=1; attempt<=TX_WAIT_ATTEMPTS; attempt++)); do
        if query tx "$hash" > "$COMMITTED_TX" 2> "$RESULT_DIR/$label-query.err"; then
            jq -e --arg hash "$hash" '(.tx_response // .) | (.txhash | ascii_upcase) == ($hash | ascii_upcase) and
                (.height | tonumber) > 0 and (.code | tonumber) == 0' "$COMMITTED_TX" >/dev/null || {
                jq . "$COMMITTED_TX" >&2 || true; fail "committed tx failed or response invalid: $COMMITTED_TX";
            }
            return 0
        fi
        if ((attempt < TX_WAIT_ATTEMPTS)); then sleep "$TX_WAIT_INTERVAL"; fi
    done
    fail "tx $hash not confirmed; inspect $RESULT_DIR and query the hash before retrying"
}

propose() { submit_upgrade_proposal draft propose "$@"; }
propose-by-time() { submit_upgrade_proposal draft-by-time propose-by-time "$@"; }

submit_upgrade_proposal() {
    local draft_command=$1 label=$2 id
    shift 2
    require_key val1
    "$draft_command" "$@"
    broadcast val1 "$GOV_FEES" "$label" gov submit-proposal "$RESULT_DIR/proposal.json"
    id=$(jq -er '(.tx_response // .) | [.events[]?, .logs[]?.events[]?] |
        [.[] | select(.type == "submit_proposal") | .attributes[]? | select(.key == "proposal_id") | .value] |
        unique | select(length == 1) | .[0] | select(test("^[1-9][0-9]*$"))' "$COMMITTED_TX") ||
        fail "proposal already committed; inspect $COMMITTED_TX for its ID; do not resubmit"
    printf 'proposal_id=%s\n' "$id"
    query gov proposal "$id"
}

vote() {
    local id=$1 key
    for key in "${HUB_VAL_KEYS[@]}"; do require_key "$key"; done
    query gov proposal "$id" > "$RESULT_DIR/proposal-before.json"
    jq -e '(.proposal // .).status | tostring | . == "PROPOSAL_STATUS_VOTING_PERIOD" or . == "2"' "$RESULT_DIR/proposal-before.json" >/dev/null || fail "proposal $id is not in voting period"
    for key in "${HUB_VAL_KEYS[@]}"; do broadcast "$key" "$VOTE_FEES" "vote-$key" gov vote "$id" "$VOTE_OPTION"; done
    query gov proposal "$id"
}

unjail() { require_key "$1"; broadcast "$1" "$UNJAIL_FEES" unjail slashing unjail; }

case ${1:-} in
    -h|--help|help) usage; exit 0 ;;
    draft|propose)
        [[ $# -eq 3 ]] || { usage >&2; exit 1; }
        [[ $2 =~ ^[A-Za-z0-9][A-Za-z0-9._-]*$ ]] || fail 'invalid upgrade version'
        positive_integer "$3" 'upgrade height' ;;
    draft-by-time|propose-by-time)
        [[ $# -eq 3 ]] || { usage >&2; exit 1; }
        [[ $2 =~ ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$ ]] || fail 'invalid upgrade version' ;;
    vote)
        [[ $# -eq 2 ]] || { usage >&2; exit 1; }
        positive_integer "$2" 'proposal ID'
        case $VOTE_OPTION in yes|no|abstain|no_with_veto) ;; *) fail 'invalid VOTE_OPTION' ;; esac ;;
    unjail)
        [[ $# -eq 2 && -n ${2:-} && $2 != -* ]] || fail 'unjail requires one key name' ;;
    *) usage >&2; exit 1 ;;
esac
prepare "$1"
"$@"