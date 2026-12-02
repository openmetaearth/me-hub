#!/usr/bin/env bash
set -Eeuo pipefail
source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/common.sh"

recover_test_key() {
 # Public test mnemonic only; never use these accounts for real funds.
 local global_dict="sign wise lyrics find brass grass already urge invite vibrant arrow grow dune theme trust mix napkin ball pause sponsor bacon capable flip people"
 local index=$1 name=$2
 shift 2
 printf '%s\n' "$global_dict" | "$MED_BIN" keys add "$name" \
  --recover --no-backup --key-type secp256k1 --coin-type 118 \
  --hd-path "m/44'/118'/0'/0/0/$index" --keyring-backend test \
  --home "$RESULT_DIR/derived-keys" --output json "$@"
}

derive_test_address() {
 recover_test_key "$1" "$2" --dry-run | jq -er '.address | select(type == "string" and startswith("me1"))'
}

generate_equity_addresses() {
 local index address
 TARGETS=()
 # setup_4validator.sh uses 11-14 for val1-val4; reserve 21-22 for equity tests.
 for index in 21 22; do
  address=$(derive_test_address "$index" "regiongov-equity-$index") \
   || fail "could not derive equity address at index $index"
  TARGETS+=("$address")
 done
}

generate_operator_address() {
 local address name="regiongov-operator-$NEW_OPERATOR_INDEX"
 [[ $NEW_OPERATOR_INDEX =~ ^[0-9]+$ ]] || fail 'NEW_OPERATOR_INDEX must be a nonnegative HD index'
 # Recover a signing key, not just a dry-run address. Never overwrite the node keyring.
 recover_test_key "$NEW_OPERATOR_INDEX" "$name" > "$RESULT_DIR/new-operator-key.json" \
  || fail "could not recover operator key at index $NEW_OPERATOR_INDEX"
 address=$(jq -er '.address | select(type == "string" and startswith("me1"))' "$RESULT_DIR/new-operator-key.json") \
  || fail 'could not read the recovered operator account'
 # Re-encode with the validator prefix AND checksum; replacing "me1" is invalid.
 NEW_OPERATOR=$("$MED_BIN" keys show "$name" -a --bech val \
  --home "$RESULT_DIR/derived-keys" --keyring-backend test) \
  || fail 'could not read the recovered validator operator address'
 printf 'Recovered operator key: %s (%s, HD index %s)\n' "$name" "$address" "$NEW_OPERATOR_INDEX"
 printf 'Operator keyring: %s/derived-keys (backend: test; retained after this case)\n' "$RESULT_DIR"
}

prepare_equity() {
 local key address
 if [[ -n $EQUITY_ADDRESSES ]]; then
  read -r -a TARGETS <<< "$EQUITY_ADDRESSES"
 else
  generate_equity_addresses
 fi
 (( ${#TARGETS[@]} >= 2 )) || fail 'set EQUITY_ADDRESSES to at least two test addresses'
 TARGET_JSON=$(printf '%s\n' "${TARGETS[@]}" | jq -R . | jq -s .)
 printf '%s\n' "$TARGET_JSON" | assert_json 'map(ascii_downcase) | length == (unique | length)'
 for key in val1 val2 val3 val4 "$OPERATOR_KEY"; do
  address=$(key_address "$key") || fail "could not read operator key $key"
  if printf '%s\n' "$TARGET_JSON" | jq -e --arg address "$address" 'map(ascii_downcase) | index($address | ascii_downcase) != null' >/dev/null; then
   fail "equity addresses must not include operator key $key ($address)"
  fi
 done
 printf '%s\n' "$TARGET_JSON" > "$RESULT_DIR/equity-addresses.json"
 printf 'Equity addresses: %s\n' "$TARGET_JSON"
 OLD_EQUITY=$(query equity "$REGION_ID" | jq -c '.equity.addresses // []')
 printf '%s\n' "$OLD_EQUITY" > "$RESULT_DIR/original-equity.json"
}

setup_equity() {
 send_tx "$OPERATOR_KEY" submit-equity-update "$REGION_ID" "${TARGETS[@]}"
 approve "$(event_id action_id)"
 assert_equity "$TARGET_JSON"
}

restore_equity() {
 local restore=()
 while IFS= read -r address; do restore+=("$address"); done < <(printf '%s' "$OLD_EQUITY" | jq -r '.[]')
 send_tx "$OPERATOR_KEY" submit-equity-update "$REGION_ID" ${restore[@]+"${restore[@]}"}
 approve "$(event_id action_id)"
 assert_equity "$OLD_EQUITY"
}

prepare_equity_treasury() {
 [[ $REGION_ID == chn ]] || fail 'this test requires REGION_ID=chn'
 local index address dao
 EQUITY_KEY_OPTIONS=("${KEY[@]}")
 if [[ -z $EQUITY_ADDRESSES ]]; then
  local addresses=()
  # Three equities: one proposes and the other two vote (2/3 exceeds 51%).
  # Index 23 remains reserved for operator replacement.
  for index in 21 22 24; do
   address=$(recover_test_key "$index" "regiongov-equity-$index" | jq -er '.address | select(type == "string" and startswith("me1"))') \
    || fail "could not recover equity test key at index $index"
   addresses+=("$address")
  done
  EQUITY_ADDRESSES="${addresses[*]}"
  # Keep the node's client configuration, but sign with an isolated test keyring.
  EQUITY_KEY_OPTIONS=(--home ./nodes/hub-nodes/node1 --keyring-dir "$RESULT_DIR/derived-keys" --keyring-backend test)
 fi
 prepare_equity
 (( ${#TARGETS[@]} >= 3 )) || fail 'set EQUITY_ADDRESSES to at least three test addresses with keys in the configured keyring'
 dao=$(key_address "$DAO_KEY")
 for address in "${TARGETS[@]}"; do
  [[ $address != "$dao" ]] || fail 'equity test accounts must differ from the DAO'
  "$MED_BIN" keys show "$address" -a "${EQUITY_KEY_OPTIONS[@]}" >/dev/null \
   || fail "no signing key for equity address $address"
 done
}

send_equity_tx() {
 local KEY=("${EQUITY_KEY_OPTIONS[@]}")
 send_tx "$@"
}

expect_equity_unauthorized() {
 local signer=$1 reason=$2
 shift 2
 # Auto gas would fail during simulation, without a committed permission check.
 [[ $REJECT_GAS =~ ^[1-9][0-9]*$ ]] || fail 'REJECT_GAS must be a positive fixed gas limit'
 local GAS=$REJECT_GAS
 local KEY=("${EQUITY_KEY_OPTIONS[@]}")
 send_module_tx_expect_result "$signer" regiongov 2 regiongov "$@"
 printf '%s' "$TX_JSON" | assert_json --arg reason "$reason" '(.raw_log // "" | contains($reason))'
}

reject_action() {
 local id=$1
 send_tx "$DAO_KEY" reject-pending-action "$id"
 action_status "$id" PENDING_ACTION_STATUS_REJECTED
}

test_submit_equity_update() {
 local id
 send_tx "$OPERATOR_KEY" submit-equity-update "$REGION_ID" "${TARGETS[@]}"
 id=$(event_id action_id)
 action_status "$id" PENDING_ACTION_STATUS_PENDING
 query pending-action "$id" | assert_json --argjson expected "$TARGET_JSON" '.action.addresses == $expected'
 assert_equity "$OLD_EQUITY"
 reject_action "$id"
 assert_equity "$OLD_EQUITY"
}

test_approve_pending_action() {
 setup_equity
 restore_equity
}

test_reject_pending_action() {
 local id
 send_tx "$OPERATOR_KEY" submit-equity-update "$REGION_ID" "${TARGETS[@]}"
 id=$(event_id action_id)
 reject_action "$id"
 assert_equity "$OLD_EQUITY"
}

test_submit_freeze_equity() {
 local id address
 setup_equity
 send_tx "$OPERATOR_KEY" submit-freeze-equity "$REGION_ID" "${TARGETS[@]}"
 id=$(event_id action_id)
 action_status "$id" PENDING_ACTION_STATUS_PENDING
 assert_frozen false
 approve "$id"
 assert_frozen true
 for address in "${TARGETS[@]}"; do send_tx "$DAO_KEY" unfreeze-equity "$REGION_ID" "$address"; done
 assert_frozen false
 restore_equity
}

test_submit_unfreeze_equity() {
 local id address
 setup_equity
 for address in "${TARGETS[@]}"; do send_tx "$DAO_KEY" freeze-equity "$REGION_ID" "$address"; done
 assert_frozen true
 send_tx "$OPERATOR_KEY" submit-unfreeze-equity "$REGION_ID" "${TARGETS[@]}"
 id=$(event_id action_id)
 action_status "$id" PENDING_ACTION_STATUS_PENDING
 assert_frozen true
 approve "$id"
 assert_frozen false
 restore_equity
}

assert_first_frozen() {
 query equity-freezes "$REGION_ID" | assert_json --arg a "${TARGETS[0]}" 'any(.freezes[]; .address == $a and .frozen)'
}

test_freeze_equity() {
 setup_equity
 send_tx "$DAO_KEY" freeze-equity "$REGION_ID" "${TARGETS[0]}"
 assert_first_frozen
 send_tx "$DAO_KEY" unfreeze-equity "$REGION_ID" "${TARGETS[0]}"
 assert_frozen false
 restore_equity
}

test_unfreeze_equity() {
 setup_equity
 send_tx "$DAO_KEY" freeze-equity "$REGION_ID" "${TARGETS[0]}"
 assert_first_frozen
 send_tx "$DAO_KEY" unfreeze-equity "$REGION_ID" "${TARGETS[0]}"
 assert_frozen false
 restore_equity
}

assert_regions_frozen() {
 local region
 for region in "${REGIONS[@]}"; do
  query region-freeze "$region" | assert_json --argjson expected "$1" '.frozen == $expected'
 done
}

test_freeze_region() {
 send_tx "$DAO_KEY" freeze-region "${REGIONS[@]}"
 assert_regions_frozen true
}

test_unfreeze_region() {
 send_tx "$DAO_KEY" unfreeze-region "${REGIONS[@]}"
 assert_regions_frozen false
}

# Resolve the operator's account from the same key as the on-chain valoper,
# without rewriting Bech32 prefixes or changing the DAO's treasury settings.
region_operator_account() {
 local region=$1 operator voters=() key valoper
 operator=$("$MED_BIN" query staking region "$region" "${NET[@]}" --output json | jq -er '.region.operator_address') || return 1
 read -r -a voters <<< "$VOTER_KEYS"
 for key in "$OPERATOR_KEY" "${voters[@]}" val1 val2 val3 val4; do
  valoper=$("$MED_BIN" keys show "$key" --bech val -a "${KEY[@]}" 2>/dev/null) || continue
  if [[ $valoper == "$operator" ]]; then key_address "$key"; return; fi
 done
 fail "no local operator key matches region $region; update OPERATOR_KEY or VOTER_KEYS"
}

submit_test_proposal() {
 local kind=$1 receiver='' PERIOD
 PERIOD=$(query params | jq -er '.params.min_voting_period')
 if [[ $kind == replace-operator ]]; then require_new_operator; else receiver=$(region_operator_account "$REGION_ID"); fi
 jq -n --arg region "$REGION_ID" --arg receiver "$receiver" --arg operator "$NEW_OPERATOR" --arg period "$PERIOD" --arg kind "$kind" '
 {title:("med binary test " + $kind),summary:"med binary proposal test",voting_period:$period} +
 (if $kind == "treasury" then {kind:"PROPOSAL_KIND_TREASURY_WITHDRAW",treasury:{withdrawals:[{region_id:$region,receiver:$receiver,amount:[{denom:"umec",amount:"10"}]}]}}
 elif $kind == "replace-operator" then {kind:"PROPOSAL_KIND_REPLACE_REGION_OPERATOR",replace_operator:{region_id:$region,new_operator:$operator}}
 else error("unknown proposal kind: " + $kind) end)' > "$RESULT_DIR/$kind.json"
 echo "Proposal JSON: $RESULT_DIR/$kind.json"
 cat "$RESULT_DIR/$kind.json"
 send_tx "$DAO_KEY" submit-proposal "$RESULT_DIR/$kind.json"
 PROPOSAL_ID=$(event_id proposal_id)
 query proposal "$PROPOSAL_ID" | assert_json '.proposal.status == "PROPOSAL_STATUS_VOTING"'
 query electors "$PROPOSAL_ID" > "$RESULT_DIR/electors-$PROPOSAL_ID.json"
 assert_json '(.electors | length) > 0 and all(.electors[]; (.operator | startswith("me1")) and (.region_id | ascii_downcase) != "me_earth" and (.region_id | ascii_downcase) != "experience_region")' < "$RESULT_DIR/electors-$PROPOSAL_ID.json"
 query votes "$PROPOSAL_ID" | assert_json '(.votes // [] | length) == 0'
}

vote_test_dao() {
 local option=$1 stage=${2:-dao-$1}
 send_tx "$DAO_KEY" vote "$PROPOSAL_ID" "$option"
 query proposal "$PROPOSAL_ID" > "$RESULT_DIR/$stage.json"
 assert_json --arg option "$option" '
  .proposal.status == "PROPOSAL_STATUS_VOTING" and
  .proposal.dao_vote == ("DAO_VOTE_" + ($option | ascii_upcase))
 ' < "$RESULT_DIR/$stage.json"
}

veto_test_proposal() {
 local period
 period=$(query proposal "$PROPOSAL_ID" | jq -er '.proposal.voting_period')
 # NO records the DAO's only ballot; it does not end voting immediately.
 vote_test_dao no
 wait_for_proposal_status "$period" PROPOSAL_STATUS_REJECTED
 query proposal "$PROPOSAL_ID" | assert_json '.proposal.dao_vote == "DAO_VOTE_NO"'
}

test_submit_treasury_proposal() {
 submit_test_proposal treasury
 veto_test_proposal
}

expect_invalid_receiver_args() {
 local reason=$1 log="$RESULT_DIR/invalid-receivers.log"
 shift
 if "$MED_BIN" tx regiongov set-treasury-receivers "$REGION_ID" "$@" \
  --from "$DAO_KEY" --generate-only "${KEY[@]}" >"$log" 2>&1; then
  fail "CLI accepted invalid receiver arguments: $*"
 fi
 grep -Eiq "$reason" "$log" || fail "unexpected CLI error; see $log"
}

test_set_treasury_receivers_rejected() {
 local signer dao valoper uppercase
 signer=$(key_address "$OPERATOR_KEY")
 dao=$(key_address "$DAO_KEY")
 [[ $signer != "$dao" ]] || fail 'OPERATOR_KEY must not be the DAO'
 [[ $REJECT_GAS =~ ^[1-9][0-9]*$ ]] || fail 'REJECT_GAS must be a positive fixed gas limit'

 # A valid pair signed by a non-DAO must reach DeliverTx and fail authorization.
 GAS="$REJECT_GAS" send_module_tx_expect_result "$OPERATOR_KEY" regiongov 2 regiongov \
  set-treasury-receivers "$REGION_ID" "$signer" "$dao"
 # Argument/ValidateBasic failures must not broadcast or be mistaken for network errors.
 valoper=$(current_region_operator)
 uppercase=$(printf '%s' "$signer" | tr '[:lower:]' '[:upper:]')
 expect_invalid_receiver_args 'accepts between 1 and 3 arg' "$signer" "$dao" "$signer"
 expect_invalid_receiver_args 'distinct' "$signer" "$uppercase"
 expect_invalid_receiver_args 'bech32|prefix' "$signer" "$valoper"
}

# Submit as DAO to exercise the receiver rule independently of proposer permissions.
# Optional second region/receiver makes a single multi-withdrawal proposal.
check_receiver_proposal() {
 local name=$1 expected=$2 region=$3 receiver=$4 other=${5:-} second=${6:-}
 local file="$RESULT_DIR/$name.json" period before id
 period=$(query params | jq -er '.params.min_voting_period')
 jq -n --arg name "$name" --arg period "$period" --arg region "$region" --arg receiver "$receiver" \
  --arg other "$other" --arg second "$second" '
  def withdrawal($r; $a): {region_id:$r,receiver:$a,amount:[{denom:"umec",amount:"1"}]};
  {kind:"PROPOSAL_KIND_TREASURY_WITHDRAW",title:$name,voting_period:$period,
   treasury:{withdrawals:([withdrawal($region; $receiver)] +
    (if $other == "" then [] else [withdrawal($other; $second)] end))}}' > "$file"
 case "$expected" in
  accept)
   send_tx "$DAO_KEY" submit-proposal "$file"
   id=$(event_id proposal_id)
   query proposal "$id" | assert_json --slurpfile submitted "$file" \
    '.proposal.status == "PROPOSAL_STATUS_VOTING" and .proposal.treasury.withdrawals == $submitted[0].treasury.withdrawals'
   # Veto immediately; these tests check admission, not payment or tally.
   send_tx "$DAO_KEY" vote "$id" no ;;
  reject)
   before=$(query proposals --count-total --limit 1 | jq -er '.pagination.total')
   GAS="$REJECT_GAS" send_module_tx_expect_result "$DAO_KEY" regiongov 18 regiongov submit-proposal "$file"
   printf '%s' "$TX_JSON" | assert_json --arg region "${other:-$region}" --arg receiver "${second:-$receiver}" \
    '(.raw_log // "") | contains("receiver " + $receiver + ", region " + $region)'
   query proposals --count-total --limit 1 | assert_json --arg count "$before" '.pagination.total == $count' ;;
  *) fail "unknown receiver test expectation: $expected" ;;
 esac
}

# Standalone: use a disposable chain with fresh receiver settings and two funded treasuries.
# Only REGION_ID's receiver list is modified; it is cleared again at the end.
test_treasury_receiver_allowlist() {
 local operator other_operator dao first second
 [[ $REJECT_GAS =~ ^[1-9][0-9]*$ ]] || fail 'REJECT_GAS must be a positive fixed gas limit'
 operator=$(region_operator_account "$REGION_ID")
 other_operator=$(region_operator_account "$OTHER_REGION_ID")
 dao=$(key_address "$DAO_KEY")
 first=$(key_address val1)
 second=$(key_address val2)
 printf '%s\n' "$operator" "$other_operator" "$dao" "$first" "$second" | jq -R . | jq -s . \
  | assert_json 'length == (unique | length)'
 query treasury-receivers "$REGION_ID" | assert_json '(.treasury_receivers.addresses | length) == 0'
 query treasury-receivers "$OTHER_REGION_ID" | assert_json '(.treasury_receivers.addresses | length) == 0'
 printf 'Disposable-chain test: replacing and clearing the receivers of %s\n' "$REGION_ID"

 check_receiver_proposal default-operators accept "$REGION_ID" "$operator" "$OTHER_REGION_ID" "$other_operator"
 check_receiver_proposal dao-not-implicit reject "$REGION_ID" "$dao"
 check_receiver_proposal foreign-operator-not-implicit reject "$REGION_ID" "$other_operator"

 send_tx "$DAO_KEY" set-treasury-receivers "$REGION_ID" "$dao" "$other_operator"
 check_receiver_proposal first-slot accept "$REGION_ID" "$dao"
 check_receiver_proposal second-slot accept "$REGION_ID" "$other_operator"
 check_receiver_proposal foreign-second-withdrawal reject "$REGION_ID" "$dao" "$OTHER_REGION_ID" "$dao"

 send_tx "$DAO_KEY" set-treasury-receivers "$REGION_ID" "$first" "$second"
 query treasury-receivers "$REGION_ID" | assert_json --arg a "$first" --arg b "$second" '.treasury_receivers.addresses == [$a, $b]'
 check_receiver_proposal removed-first reject "$REGION_ID" "$dao"
 check_receiver_proposal removed-second reject "$REGION_ID" "$other_operator"
 check_receiver_proposal replacement-first accept "$REGION_ID" "$first"
 check_receiver_proposal replacement-second accept "$REGION_ID" "$second"
 send_tx "$DAO_KEY" set-treasury-receivers "$REGION_ID" "$second"
 query treasury-receivers "$REGION_ID" | assert_json --arg a "$second" '.treasury_receivers.addresses == [$a]'
 check_receiver_proposal removed-by-single reject "$REGION_ID" "$first"
 send_tx "$DAO_KEY" set-treasury-receivers "$REGION_ID"
 query treasury-receivers "$REGION_ID" | assert_json '(.treasury_receivers.addresses | length) == 0'
 check_receiver_proposal removed-by-clear reject "$REGION_ID" "$second"
 check_receiver_proposal operator-still-allowed accept "$REGION_ID" "$operator"
}

test_submit_operator_proposal() {
 submit_test_proposal replace-operator
 veto_test_proposal
}

test_vote() {
 local OPERATOR
 OPERATOR=$(key_address "$OPERATOR_KEY")
 submit_test_proposal treasury
 assert_json --arg voter "$OPERATOR" 'any(.electors[]; .operator == $voter)' < "$RESULT_DIR/electors-$PROPOSAL_ID.json"
 send_tx "$OPERATOR_KEY" vote "$PROPOSAL_ID" yes
 query votes "$PROPOSAL_ID" | assert_json --arg voter "$OPERATOR" 'any(.votes[]; .voter == $voter and .option == "VOTE_OPTION_YES")'
 veto_test_proposal
}

pass_test_proposal() {
 local kind=$1 voter period
 local voters=()
 read -r -a voters <<< "$VOTER_KEYS"
 for voter in "${voters[@]}"; do key_address "$voter" >/dev/null; done
 period=$(query params | jq -er '.params.min_voting_period')
 submit_test_proposal "$kind"
 for voter in "${voters[@]}"; do send_tx "$voter" vote "$PROPOSAL_ID" yes; done
 send_tx "$DAO_KEY" vote "$PROPOSAL_ID" yes
 wait_for_proposal_pass "$period"
}

wait_for_proposal_pass() { wait_for_proposal_status "$1" PROPOSAL_STATUS_PASSED; }

wait_for_proposal_status() {
 local period=$1 expected=$2 status deadline end_time block_time
 end_time=$(query proposal "$PROPOSAL_ID" | jq -er '.proposal.voting_end_time | sub("\\.[0-9]+Z$"; "Z") | fromdateiso8601')
 deadline=$((SECONDS + period + TX_TIMEOUT))
 echo "Waiting for proposal $PROPOSAL_ID to reach $expected at voting expiry (voting period: $period seconds)..."
 while (( SECONDS < deadline )); do
  status=$(query proposal "$PROPOSAL_ID" | jq -er '.proposal.status')
  if [[ $status == "$expected" ]]; then
   block_time=$("$MED_BIN" query block "${NET[@]}" | jq -er '.block.header.time | sub("\\.[0-9]+Z$"; "Z") | fromdateiso8601')
   # Require committed chain time past the deadline, including fractional seconds.
   if (( block_time > end_time )); then
    query proposal "$PROPOSAL_ID" | jq .
    return
   fi
  elif [[ $status != PROPOSAL_STATUS_VOTING ]]; then
   fail "proposal $PROPOSAL_ID ended with $status, expected $expected"
  fi
  sleep "$POLL_INTERVAL"
 done
 fail "proposal $PROPOSAL_ID timed out; inspect chain before rerunning"
}

test_treasury_proposal_pass() { pass_test_proposal treasury; }

test_equity_treasury_proposal_pass() {
 local params period percent threshold minimum treasury dao operator proposer voter
 local voters=("${TARGETS[@]:1}")
 proposer=${TARGETS[0]}
 params=$(query params)
 period=$(printf '%s' "$params" | jq -er '.params.min_voting_period')
 percent=$(printf '%s' "$params" | jq -er '.params.equity_withdraw_percent | select(. >= 1 and . <= 100)')
 threshold=$(printf '%s' "$params" | jq -er '.params.pass_threshold_percent')
 (( ${#voters[@]} * 100 >= ${#TARGETS[@]} * threshold )) \
  || fail "the other equity accounts cannot reach the $threshold% threshold without the proposer"
 dao=$(key_address "$DAO_KEY")

 # A 10umec withdrawal must also fit the equity percentage cap. Do not silently
 # fund the treasury: fail before changing equity state if test funds are missing.
 "$MED_BIN" query staking region "$REGION_ID" "${NET[@]}" --output json > "$RESULT_DIR/region.json"
 treasury=$(jq -er '.region.region_treasure_addr | select(length > 0)' "$RESULT_DIR/region.json")
 operator=$(key_address "$OPERATOR_KEY")
 "$MED_BIN" keys show "$OPERATOR_KEY" --bech val -a "${KEY[@]}" \
  | jq -Re --slurpfile region "$RESULT_DIR/region.json" '. == $region[0].region.operator_address' >/dev/null \
  || fail 'OPERATOR_KEY must be the current chn operator'
 "$MED_BIN" query bank spendable-balances "$treasury" --denom umec "${NET[@]}" --output json > "$RESULT_DIR/treasury-before.json"
 minimum=$(((10 * 100 + percent - 1) / percent))
 assert_json --argjson minimum "$minimum" '(.balance.amount // "0" | tonumber) >= $minimum' < "$RESULT_DIR/treasury-before.json"

 # Fund only the isolated public test accounts so they can pay transaction fees.
 for voter in "${TARGETS[@]}"; do
  send_module_tx "$DAO_KEY" bank send "$dao" "$voter" "$FUND_AMOUNT"
 done
 setup_equity
 jq -n --arg region "$REGION_ID" --arg receiver "$operator" --arg period "$period" '{
  title:"chn equity withdrawal approved by other equity accounts",
  summary:"An equity account proposes; other equities vote, with separate region operator and DAO approvals",
  kind:"PROPOSAL_KIND_TREASURY_WITHDRAW",voting_period:$period,
  treasury:{withdrawals:[{region_id:$region,receiver:$receiver,amount:[{denom:"umec",amount:"10"}]}]}
 }' > "$RESULT_DIR/equity-treasury.json"
 send_equity_tx "$proposer" submit-proposal "$RESULT_DIR/equity-treasury.json"
 PROPOSAL_ID=$(event_id proposal_id)
 query proposal "$PROPOSAL_ID" > "$RESULT_DIR/equity-proposal.json"
 assert_json --arg proposer "$proposer" --arg operator "$operator" '
  .proposal.proposer == $proposer and .proposal.status == "PROPOSAL_STATUS_VOTING" and
  .proposal.electorate == "ELECTORATE_KIND_REGION_EQUITY" and
  .proposal.required_operator == $operator
 ' < "$RESULT_DIR/equity-proposal.json"
 query electors "$PROPOSAL_ID" > "$RESULT_DIR/electors-$PROPOSAL_ID.json"
 assert_json --argjson targets "$TARGET_JSON" '
  ([.electors[].operator] | sort) == ($targets | sort) and all(.electors[]; .region_id == "chn")
 ' < "$RESULT_DIR/electors-$PROPOSAL_ID.json"

 # Equity ballots form the percentage; operator/DAO approvals are separate.
 for voter in "${voters[@]}"; do send_equity_tx "$voter" vote "$PROPOSAL_ID" yes; done
 send_tx "$OPERATOR_KEY" vote "$PROPOSAL_ID" yes
 send_tx "$DAO_KEY" vote "$PROPOSAL_ID" yes
 query votes "$PROPOSAL_ID" --limit "$((${#TARGETS[@]} + 1))" > "$RESULT_DIR/equity-votes.json"
 assert_json --arg proposer "$proposer" --arg operator "$operator" --argjson voters "$(printf '%s\n' "${voters[@]}" | jq -R . | jq -s .)" '
  (.votes // []) as $votes |
  all($voters[]; . as $voter | any($votes[]; .voter == $voter and .option == "VOTE_OPTION_YES")) and
  any($votes[]; .voter == $operator and .option == "VOTE_OPTION_YES") and
  all($votes[]; .voter != $proposer)
 ' < "$RESULT_DIR/equity-votes.json"
 wait_for_proposal_pass "$period"
 restore_equity
}

test_equity_treasury_other_region_rejected() {
 local period treasury receiver dao voter before_count receiver_before
 [[ $OTHER_REGION_ID != "$REGION_ID" && $OTHER_REGION_ID != me_earth && $OTHER_REGION_ID != experience_region ]] \
  || fail 'OTHER_REGION_ID must name a different country region'
 [[ $REJECT_GAS =~ ^[1-9][0-9]*$ ]] || fail 'REJECT_GAS must be a positive fixed gas limit'
 period=$(query params | jq -er '.params.min_voting_period')
 dao=$(key_address "$DAO_KEY")
 receiver=$(region_operator_account "$OTHER_REGION_ID") || fail 'could not resolve withdrawal region operator'
 for voter in "${TARGETS[@]}"; do
  [[ $voter != "$receiver" ]] || fail 'test receiver must not be an equity signer'
 done
 [[ $receiver != "$dao" ]] || fail 'test receiver must not be the fee-paying DAO'

 # Require an existing, funded foreign treasury and chn-only equity memberships.
 # Do not modify the other region's equity list or silently fund its treasury.
 "$MED_BIN" query staking region "$OTHER_REGION_ID" "${NET[@]}" --output json > "$RESULT_DIR/other-region.json"
 treasury=$(jq -er '.region.region_treasure_addr | select(length > 0)' "$RESULT_DIR/other-region.json")
 "$MED_BIN" query bank spendable-balances "$treasury" --denom umec "${NET[@]}" --output json \
  | assert_json '(.balance.amount // "0" | tonumber) >= 10'
 query equity "$OTHER_REGION_ID" | assert_json --argjson targets "$TARGET_JSON" '
  (.equity.addresses // [] | map(ascii_downcase)) as $foreign |
  all($targets[]; ascii_downcase as $a | $foreign | index($a) == null)'
 for voter in "$REGION_ID" "$OTHER_REGION_ID"; do
  query region-freeze "$voter" | assert_json '.frozen == false'
 done

 for voter in "${TARGETS[@]}"; do
  send_module_tx "$DAO_KEY" bank send "$dao" "$voter" "$FUND_AMOUNT"
 done
 setup_equity
 assert_frozen false
 "$MED_BIN" query bank balances "$receiver" --denom umec "${NET[@]}" --output json > "$RESULT_DIR/receiver-before.json"
 receiver_before=$(jq -er '.amount' "$RESULT_DIR/receiver-before.json")
 jq -n --arg region "$OTHER_REGION_ID" --arg receiver "$receiver" --arg period "$period" '{
  title:"chn equities cannot withdraw from another region",
  summary:"Foreign equity submission and ballots must be rejected without a treasury transfer",
  kind:"PROPOSAL_KIND_TREASURY_WITHDRAW",voting_period:$period,
  treasury:{withdrawals:[{region_id:$region,receiver:$receiver,amount:[{denom:"umec",amount:"10"}]}]}
 }' > "$RESULT_DIR/other-region-treasury.json"

 before_count=$(query proposals --count-total --limit 1 | jq -er '.pagination.total')
 expect_equity_unauthorized "${TARGETS[0]}" "an equity address can withdraw only from its own region, got $OTHER_REGION_ID" \
  submit-proposal "$RESULT_DIR/other-region-treasury.json"
 query proposals --count-total --limit 1 | assert_json --arg count "$before_count" '.pagination.total == $count'

 # A valid DAO proposal lets us test ballots, rather than voting on a nonexistent ID.
 # It retains the existing country-operator electorate, never foreign equities.
 send_tx "$DAO_KEY" submit-proposal "$RESULT_DIR/other-region-treasury.json"
 PROPOSAL_ID=$(event_id proposal_id)
 query proposal "$PROPOSAL_ID" | assert_json --arg dao "$dao" --arg region "$OTHER_REGION_ID" '
  .proposal.proposer == $dao and .proposal.status == "PROPOSAL_STATUS_VOTING" and
  .proposal.electorate == "ELECTORATE_KIND_COUNTRY_REGION_OPERATORS" and
  .proposal.treasury.withdrawals[0].region_id == $region'
 query electors "$PROPOSAL_ID" > "$RESULT_DIR/other-region-electors.json"
 assert_json '(.electors | length) > 0' < "$RESULT_DIR/other-region-electors.json"
 query votes "$PROPOSAL_ID" --count-total --limit 1 | assert_json '(.pagination.total | tonumber) == 0'
 for voter in "${TARGETS[@]}"; do
  expect_equity_unauthorized "$voter" "$voter is not an elector of proposal $PROPOSAL_ID" vote "$PROPOSAL_ID" yes
  query votes "$PROPOSAL_ID" --count-total --limit 1 | assert_json '(.pagination.total | tonumber) == 0'
  query proposal "$PROPOSAL_ID" | assert_json '.proposal.status == "PROPOSAL_STATUS_VOTING"'
 done
 send_tx "$DAO_KEY" vote "$PROPOSAL_ID" yes
 query proposal "$PROPOSAL_ID" | assert_json '.proposal.status == "PROPOSAL_STATUS_VOTING" and .proposal.dao_vote == "DAO_VOTE_YES"'
 wait_for_proposal_status "$period" PROPOSAL_STATUS_REJECTED
 query proposal "$PROPOSAL_ID" | assert_json '.proposal.dao_vote == "DAO_VOTE_YES"'
 query votes "$PROPOSAL_ID" --count-total --limit 1 | assert_json '(.pagination.total | tonumber) == 0'
 # Treasury rewards may accrue during the wait; use a non-signing receiver to
 # prove no withdrawal happened, instead of requiring a static treasury balance.
 "$MED_BIN" query bank balances "$receiver" --denom umec "${NET[@]}" --output json \
  | assert_json --arg amount "$receiver_before" '.amount == $amount'
 restore_equity
}

current_region_operator() {
 "$MED_BIN" query staking region "$REGION_ID" "${NET[@]}" --output json \
  | jq -er '.region.operator_address | select(startswith("mevaloper1"))'
}

assert_region_operator() {
 "$MED_BIN" query staking region "$REGION_ID" "${NET[@]}" --output json \
  | assert_json --arg operator "$1" '.region.operator_address == $operator'
}

require_new_operator() {
 local current
 current=$(current_region_operator)
 # DAO submits the proposal; OPERATOR_KEY need not be the current operator.
 # Actual voter keys are checked against the proposal's electorate snapshot.
 [[ -n $NEW_OPERATOR ]] || generate_operator_address
 [[ $(printf '%s' "$NEW_OPERATOR" | tr '[:upper:]' '[:lower:]') != $(printf '%s' "$current" | tr '[:upper:]' '[:lower:]') ]] \
  || fail "NEW_OPERATOR equals current operator $current; choose another NEW_OPERATOR_INDEX (default 23) or an unused NEW_OPERATOR"
 printf '%s\n' "$current" > "$RESULT_DIR/original-operator.txt"
 printf '%s\n' "$NEW_OPERATOR" > "$RESULT_DIR/new-operator.txt"
 printf 'Current operator: %s\nNew operator: %s\n' "$current" "$NEW_OPERATOR"
}

operator_replacement_notice() {
 printf 'Region %s now uses operator %s; no automatic rollback.\n' "$REGION_ID" "$NEW_OPERATOR"
 printf 'Before later tests, retain/fund its signing key and update OPERATOR_KEY/VOTER_KEYS; choose another unused NEW_OPERATOR_INDEX or NEW_OPERATOR.\n'
}

test_operator_proposal_pass() {
 pass_test_proposal replace-operator
 assert_region_operator "$NEW_OPERATOR"
 operator_replacement_notice
}

vote_operator_threshold_yes() {
 local threshold=$1 eligible required voter address dao selected
 local voters=() addresses=()
 read -r -a voters <<< "$VOTER_KEYS"
 eligible=$(jq -er '.electors | length | select(. > 0)' "$RESULT_DIR/electors-$PROPOSAL_ID.json")
 # Reach 51% using real, distinct operator ballots, rounded up to whole voters.
 required=$(((eligible * threshold + 99) / 100))
 (( ${#voters[@]} >= required )) || fail "set VOTER_KEYS to at least $required eligible operator keys ($eligible electors)"
 dao=$(key_address "$DAO_KEY")
 for voter in "${voters[@]:0:required}"; do
  address=$(key_address "$voter")
  [[ $address != "$dao" ]] || fail 'DAO approval does not count as an operator ballot'
  assert_json --arg voter "$address" 'any(.electors[]; .operator == $voter)' < "$RESULT_DIR/electors-$PROPOSAL_ID.json"
  addresses+=("$address")
 done
 selected=$(printf '%s\n' "${addresses[@]}" | jq -R . | jq -s .)
 printf '%s' "$selected" | assert_json 'length == (unique | length)'
 echo "Voting YES with $required/$eligible operators (threshold: $threshold%)..."
 for voter in "${voters[@]:0:required}"; do send_tx "$voter" vote "$PROPOSAL_ID" yes; done
 query votes "$PROPOSAL_ID" --limit "$eligible" > "$RESULT_DIR/operator-yes-votes.json"
 assert_json --argjson selected "$selected" --argjson eligible "$eligible" --argjson threshold "$threshold" \
  --slurpfile snapshot "$RESULT_DIR/electors-$PROPOSAL_ID.json" '
  [.votes[]? | select(.option == "VOTE_OPTION_YES") | .voter] as $yes |
  ($yes | sort) == ($selected | sort) and
  ($yes | length) == ($yes | unique | length) and
  all($yes[]; . as $voter | any($snapshot[0].electors[]; .operator == $voter)) and
  ($yes | length) * 100 >= $eligible * $threshold
 ' < "$RESULT_DIR/operator-yes-votes.json"
}

test_proposal_51pass_dao_ballot() {
 local kind=$1 option=$2 params threshold period original_operator expected other_option
 [[ $REJECT_GAS =~ ^[1-9][0-9]*$ ]] || fail 'REJECT_GAS must be a positive fixed gas limit'
 params=$(query params)
 threshold=$(printf '%s' "$params" | jq -er '.params.pass_threshold_percent')
 [[ $threshold == 51 ]] || fail "this test requires pass_threshold_percent=51, got $threshold"
 period=$(printf '%s' "$params" | jq -er '.params.min_voting_period')
 if [[ $kind == replace-operator ]]; then original_operator=$(current_region_operator); fi
 submit_test_proposal "$kind"
 vote_operator_threshold_yes "$threshold"

 if [[ $option == yes ]]; then
  expected=PROPOSAL_STATUS_PASSED
  other_option=no
 else
  expected=PROPOSAL_STATUS_REJECTED
  other_option=yes
 fi
 vote_test_dao "$option"
 # Bypass simulation and check the committed ErrAlreadyVoted (regiongov code 6).
 GAS="$REJECT_GAS" send_module_tx_expect_result "$DAO_KEY" regiongov 6 regiongov vote "$PROPOSAL_ID" "$other_option"
 query proposal "$PROPOSAL_ID" | assert_json --arg option "$option" '
  .proposal.status == "PROPOSAL_STATUS_VOTING" and
  .proposal.dao_vote == ("DAO_VOTE_" + ($option | ascii_upcase))'
 if [[ $kind == replace-operator ]]; then assert_region_operator "$original_operator"; fi
 wait_for_proposal_status "$period" "$expected"
 query proposal "$PROPOSAL_ID" > "$RESULT_DIR/after-voting-end.json"
 assert_json --arg status "$expected" --arg option "$option" '
  .proposal.status == $status and .proposal.dao_vote == ("DAO_VOTE_" + ($option | ascii_upcase))
 ' < "$RESULT_DIR/after-voting-end.json"
 if [[ $kind == replace-operator ]]; then
  if [[ $option == yes ]]; then
   assert_region_operator "$NEW_OPERATOR"
   operator_replacement_notice
  else
   assert_region_operator "$original_operator"
  fi
 fi
}

test_treasury_proposal_51pass_daoveto() { test_proposal_51pass_dao_ballot treasury no; }

test_treasury_proposal_51pass_daoyes() { test_proposal_51pass_dao_ballot treasury yes; }

test_replaceoperator_proposal_51pass_daoveto() { test_proposal_51pass_dao_ballot replace-operator no; }

test_replaceoperator_proposal_51pass_daoyes() { test_proposal_51pass_dao_ballot replace-operator yes; }

test_queries() {
 "$ROOT/queries.sh" all > "$RESULT_DIR/queries.jsonl"
 jq -se --arg region "$REGION_ID" 'length == 10 and any(.[]; .treasury_receivers.region_id == ($region | ascii_downcase))' "$RESULT_DIR/queries.jsonl" >/dev/null
}

fund_validators() {
 local dao key address
 dao=$(key_address "$DAO_KEY")
 for key in val1 val2 val3 val4; do
  address=$(key_address "$key") || fail "could not resolve $key before funding"
  printf 'Funding %s (%s): %s from %s\n' "$key" "$address" "$FUND_AMOUNT" "$DAO_KEY"
  send_module_tx "$DAO_KEY" bank send "$dao" "$address" "$FUND_AMOUNT"
 done
}

run_case() (
 echo "=== $1 ==="
 RESULT_DIR=$(mktemp -d "${TMPDIR:-/tmp}/regiongov.$1.XXXXXX")
 echo "Results: $RESULT_DIR"
 # The standalone receiver test sends only DAO transactions; no validator funding needed.
 if [[ $1 != test_queries && $1 != test_treasury_receiver_allowlist && ${REGIONGOV_SUITE_PREFUNDED:-0} != 1 ]]; then
  fund_validators
 fi
 case $1 in
  test_equity_treasury_proposal_pass|test_equity_treasury_other_region_rejected) prepare_equity_treasury ;;
  test_*equity*|test_approve_pending_action|test_reject_pending_action) prepare_equity ;;
  test_freeze_region|test_unfreeze_region)
   REGIONS=("$REGION_ID")
   [[ -z $SECOND_REGION_ID ]] || REGIONS+=("$SECOND_REGION_ID") ;;
 esac
 "$1"
 echo "PASS: $1"
)

# All operator-dependent cases must finish before the one successful replacement.
# test_operator_proposal_pass remains a standalone command: the final DAO YES case
# also covers its successful replacement, without reusing obsolete signing keys.
TESTS=(test_submit_equity_update test_approve_pending_action test_reject_pending_action test_submit_freeze_equity test_submit_unfreeze_equity test_freeze_equity test_unfreeze_equity test_freeze_region test_unfreeze_region test_set_treasury_receivers_rejected test_submit_treasury_proposal test_submit_operator_proposal test_vote test_treasury_proposal_pass test_treasury_proposal_51pass_daoveto test_treasury_proposal_51pass_daoyes test_equity_treasury_proposal_pass test_equity_treasury_other_region_rejected test_replaceoperator_proposal_51pass_daoveto test_queries test_replaceoperator_proposal_51pass_daoyes)

run_all() {
 local RESULT_DIR
 RESULT_DIR=$(mktemp -d "${TMPDIR:-/tmp}/regiongov.all.XXXXXX")
 printf 'Preflight results: %s\n' "$RESULT_DIR"
 require_new_operator
 fund_validators
 # Keep the same generated/explicit address in every fresh test process.
 export NEW_OPERATOR
 local test result=0 passed=0 failed=0 skipped=0 index=0 started=$SECONDS
 local results=()
 for test in "${TESTS[@]}"; do
  index=$((index + 1))
  if (( failed > 0 )); then
   results+=("SKIP  $test")
   skipped=$((skipped + 1))
   continue
  fi
  printf '\n[%d/%d] %s\n' "$index" "${#TESTS[@]}" "$test"
  # Use a fresh Bash process: testing run_case in an if would disable its errexit.
  if REGIONGOV_SUITE_PREFUNDED=1 "$BASH" "$ROOT/run.sh" "$test"; then
   results+=("PASS  $test")
   passed=$((passed + 1))
  else
   result=$?
   results+=("FAIL  $test (exit $result)")
   failed=$((failed + 1))
  fi
 done
 printf '\n=== Test summary ===\n'
 printf '%s\n' "${results[@]}"
 printf 'Total: %d, passed: %d, failed: %d, skipped: %d, elapsed: %ds\n' \
  "${#TESTS[@]}" "$passed" "$failed" "$skipped" "$((SECONDS - started))"
 if (( failed > 0 )); then
  printf 'Stopped after the first failure; inspect the chain and test results before rerunning.\n' >&2
 fi
 return "$result"
}

main() {
 if (( $# == 0 )); then
  printf 'Usage: run.sh <all|command_name>\n'
  printf '  all: run the ordered suite, stopping on the first failure; one operator replacement runs last\n'
  printf '%s\n' "${TESTS[@]}"
  printf '  test_operator_proposal_pass: standalone only; all covers success in the final DAO YES case\n'
  printf '  test_treasury_receiver_allowlist: standalone on a disposable chain; sets, replaces, and clears REGION_ID receivers\n'
  return
 fi
 (( $# == 1 )) || fail 'specify one command name'
 if [[ $1 == all ]]; then
  run_all
  return
 fi
 case " ${TESTS[*]} test_operator_proposal_pass test_treasury_receiver_allowlist " in
  *" $1 "*) run_case "$1" ;;
  *) fail "unknown command: $1" ;;
 esac
}

if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
 main "$@"
fi
