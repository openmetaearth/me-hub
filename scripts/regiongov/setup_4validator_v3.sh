#!/usr/bin/env bash
# Fresh, disposable ME Hub v3 testnet. Never use a production mnemonic here.
set -euo pipefail
umask 077

usage() {
  cat <<'EOF'
Usage: bash setup_4validator_v3.sh [all|init|start|check]
  all   Create a new network, start it and register four validators (default).
  init  Generate four node homes, validate genesis and write docker-compose.yml.
  start Run Compose up -d on an initialized network and finish any missing registrations.
  check Check a running network for all four consensus signers (no restart or tx).

Requires Compose v2 or newer (prefers docker-compose, falls back to docker compose).
SIGNATURE_TIMEOUT defaults to 120 seconds. Both start and check accept old compose.yaml setups.

For init/all set MED_IMAGE to a locally available ME Hub v3 image containing med.
WORK_DIR defaults to ./regiongov-v3 and must not exist for initialization.
Optional init settings: ME_CHAIN_ID, RPC_PORT, GRPC_PORT, API_PORT, EVM_PORT,
TEST_MNEMONIC_FILE (disposable test mnemonic; otherwise generates fresh keys).
EOF
}
die() { printf 'ERROR: %s\n' "$*" >&2; exit 1; }
mode=${1:-all}
case "$mode" in -h|--help) usage; exit 0 ;; init|start|check|all) ;; *) usage >&2; exit 2 ;; esac
(( $# <= 1 )) || die 'expected at most one command'
for tool in docker jq curl; do command -v "$tool" >/dev/null || die "$tool is required"; done
if version=$(docker-compose version --short 2>/dev/null) && [[ $version =~ ^v?([0-9]+)\. && ${BASH_REMATCH[1]} -ge 2 ]]; then
  compose_cli=(docker-compose)
elif docker compose version >/dev/null 2>&1; then
  compose_cli=(docker compose)
else
  die 'Compose v2 or newer is required (docker-compose or docker compose)'
fi
signature_timeout=${SIGNATURE_TIMEOUT:-120}
[[ $signature_timeout =~ ^[1-9][0-9]{0,7}$ ]] || die 'SIGNATURE_TIMEOUT must be a positive number of seconds'

work=${WORK_DIR:-./regiongov-v3}
if [[ $mode == init || $mode == all ]]; then
  : "${MED_IMAGE:?set MED_IMAGE to a local v3 med image (tag or digest)}"
  image_id=$(docker image inspect --format '{{.Id}}' "$MED_IMAGE") || die 'load or pull the intended v3 image first'
  if [[ -n ${TEST_MNEMONIC_FILE:-} ]]; then
    [[ -s $TEST_MNEMONIC_FILE ]] || die 'empty or missing TEST_MNEMONIC_FILE'
    mnemonic=$(<"$TEST_MNEMONIC_FILE")
  fi
  mkdir -- "$work" || die "init requires a NEW directory, not $work (use start for an existing v3 setup)"
fi
cd -- "$work" || die "no such network directory: $work"
# Unique Compose project per directory; never stop/remove another project's network.
project="regiongov-v3-$(pwd -P | cksum | cut -d' ' -f1)"
compose_file=docker-compose.yml
if [[ $mode == start || $mode == check ]]; then
  # Keep the same manifest, mounts and project name on networks created by the old script.
  if [[ -f compose.yaml ]]; then compose_file=compose.yaml; fi
  [[ -s $compose_file ]] || die "no Compose manifest in $PWD; use the original WORK_DIR"
fi
compose() { "${compose_cli[@]}" -p "$project" -f "$compose_file" "$@"; }
printf 'Compose: %s -p %s -f %q\n' "${compose_cli[*]}" "$project" "$PWD/$compose_file"
node_home=/chain
homes=nodes/hub-nodes
genesis=$homes/node1/config/genesis.json
regions=('' me_earth experience_region ind chn)
# Shares of the genesis stake_tokens_pool, in umec: 54.52%, 10%, 17.76%, 17.72%.
stakes=(0 545200000000000000 100000000000000000 177600000000000000 177200000000000000)

# Use the service image, bind mount and host UID even BEFORE node processes start.
offline() { local n=$1; shift; compose run --rm --no-deps -T "node$n" "$@" --home "$node_home"; }
live() { compose exec -T node1 med "$@" --home "$node_home" --node tcp://127.0.0.1:26657; }

write_compose() {
  local i port
  local rpc=${RPC_PORT:-26657} grpc=${GRPC_PORT:-9090} api=${API_PORT:-1317} evm=${EVM_PORT:-8545}
  for port in "$rpc" "$grpc" "$api" "$evm"; do
    [[ $port =~ ^[1-9][0-9]{0,4}$ ]] && (( port <= 65535 )) || die "invalid port: $port"
  done
  cat > "$compose_file" <<EOF
name: $project
x-hub: &hub
  # Pin the inspected local image, including for later 'start' after a tag moves.
  image: "$image_id"
  pull_policy: never
  restart: "on-failure:5"
  entrypoint: ["med"]
  command: ["start", "--home", "$node_home"]
  user: "$(id -u):$(id -g)"
  environment: { HOME: /tmp }
  working_dir: /tmp
services:
EOF
  for i in 1 2 3 4; do
    mkdir -p "$homes/node$i"
    cat >> "$compose_file" <<EOF
  node$i:
    <<: *hub
    volumes: ["./$homes/node$i:$node_home"]
EOF
    if (( i == 1 )); then
      printf '    ports:\n' >> "$compose_file"
      printf '      - "127.0.0.1:%s"\n' "$rpc:26657" "$grpc:9090" "$api:1317" "$evm:8545" >> "$compose_file"
    fi
  done
  compose config --quiet
}

# Change an existing key in exactly one TOML section. Fail on template drift.
toml_set() {
  local file=$1 section=$2 key=$3 value=$4
  awk -v section="$section" -v key="$key" -v value="$value" '
    /^\[/ { group=$0 }
    group == section && $1 == key && $2 == "=" { $0=key " = " value; n++ }
    { print }
    END { if (n != 1) exit 1 }
  ' "$file" > "$file.new" || die "expected one $section $key in $file"
  mv "$file.new" "$file"
}

init_genesis() {
  local key index amount address dao meid dev airdrop dao_pk meid_pk val1
  local names=(global_dao meid_dao dev_operator airdrop val1 val2 val3 val4)
  local indices=(1 2 3 4 11 12 13 14)
  local opts=(--no-backup --key-type secp256k1 --coin-type 118 --keyring-backend test)
  # Do not accept a v2 genesis even if its image has been tagged 'v3'. Keep mint issuance history.
  jq -e '.consensus.params.block and .app_state.regiongov.params and .app_state.gov.params and .app_state.mint.issuance_height == "0"' \
    "$genesis" >/dev/null || die 'expected fresh ME Hub v3 AppGenesis (SDK 0.50 + regiongov + mint issuance history)'
  for index in "${!names[@]}"; do
    key=${names[index]}
    if [[ -n ${mnemonic:-} ]]; then
      printf '%s\n' "$mnemonic" | offline 1 keys add "$key" --recover "${opts[@]}" --hd-path "m/44'/118'/0'/0/0/${indices[index]}" >/dev/null
    else
      offline 1 keys add "$key" "${opts[@]}" >/dev/null
    fi
    address=$(offline 1 keys show "$key" -a --keyring-backend test)
    # Fund the DAO for bootstrap transactions and retain the original 10^16 umec liquid allocation.
    amount=1000000
    case "$key" in
      global_dao) dao=$address; amount=9999999993000000 ;; # total liquid allocation = 10^16
      meid_dao) meid=$address ;; dev_operator) dev=$address ;; airdrop) airdrop=$address ;; val1) val1=$address ;;
    esac
    offline 1 add-genesis-account "$address" "${amount}umec"
  done
  unset mnemonic
  dao_pk=$(offline 1 keys show global_dao -p --keyring-backend test | jq -ce 'select(.key and .["@type"])')
  meid_pk=$(offline 1 keys show meid_dao -p --keyring-backend test | jq -ce 'select(.key and .["@type"])')
  jq --arg dao "$dao" --arg meid "$meid" --arg dev "$dev" --arg airdrop "$airdrop" --arg pk1 "$dao_pk" --arg pk2 "$meid_pk" '
    def issuer($id; $addr; $pk): {did:$id, address:$addr, pubkey:$pk, kycLevel:"KYC_LEVEL_TWO", status:"DID_STATUS_ACTIVE"};
    .consensus.params.block |= (.max_bytes="4194304" | .max_gas="300000000") |
    .app_state |= (
      .dao.dao_addresses = {global_dao:$dao, meid_dao:$meid, dev_operator:$dev, airdrop_address:$airdrop} |
      .kyc.issuers = [issuer("0000000000001";$dao;$pk1), issuer("0000000000002";$meid;$pk2)] |
      .staking.params.bond_denom="umec" | .staking.params.unbonding_time="3024000s" |
      .mint.params.mint_denom="umec" | .evm.params.evm_denom="umec" | .crisis.constant_fee.denom="umec" |
      .gov.params |= (.min_deposit=[{denom:"umec",amount:"100000000"}] |
        .expedited_min_deposit=[{denom:"umec",amount:"500000000"}] | .burn_vote_veto=false |
        .max_deposit_period="600s" | .voting_period="180s" | .expedited_voting_period="90s") |
      .rollapp.params.dispute_period_in_blocks="5" | .auth.params.tx_size_cost_per_byte="100" |
      .delayedack.params.bridging_fee="0.000000000000000000" | .delayedack.params.epoch_identifier="week" |
      .eibc.params.epoch_identifier="week" |
      .slashing.params |= (.signed_blocks_window="10000" | .min_signed_per_window="0.800000000000000000" |
        .downtime_jail_duration="120s" | .slash_fraction_downtime="0.000000000000000000") |
      .bank.denom_metadata=[{description:"ME Hub testnet",base:"umec",display:"MEC",name:"MEC",symbol:"MEC",
        denom_units:[{denom:"umec",exponent:0,aliases:[]},{denom:"MEC",exponent:8,aliases:[]}]}])
  ' "$genesis" > "$genesis.new"
  mv "$genesis.new" "$genesis"
  offline 1 add-genesis-stake-pool
  offline 1 add-genesis-m-accounts
  # The v3 gentx includes BOTH CreateValidator and NewRegion for me_earth.
  offline 1 gentx global_dao "${stakes[1]}umec" --chain-id "$chain" --keyring-backend test \
    --region-id "${regions[1]}" --validator-address "$val1"
  offline 1 collect-gentxs
  # SDK 0.50's ValidateGenesisCmd is registered on the root in this app.
  # Discover its primary name, rather than retrying a real validation error.
  local validate
  validate=$(compose run --rm --no-deps -T node1 --help | awk '$1 == "validate-genesis" || $1 == "validate" {print $1}')
  case $validate in validate|validate-genesis) offline 1 "$validate" ;; *) die 'cannot locate the genesis validation command' ;; esac
}

initialize() {
  local chain=${ME_CHAIN_ID:-mechain_2401-1} i j id cli peers conf
  local ids=()
  # Node homes contain private keys (including an unencrypted test keyring).
  printf '*\n' > .gitignore
  write_compose
  printf 'Using %s (%s); med version: ' "$MED_IMAGE" "$image_id"
  compose run --rm --no-deps -T node1 version
  offline 1 init node1 --chain-id "$chain"
  init_genesis
  for i in 2 3 4; do offline "$i" init "node$i" --chain-id "$chain"; done
  # SDK server command names differ between builds; accept only an actual node ID.
  for cli in comet tendermint cometbft; do
    if id=$(offline 1 "$cli" show-node-id 2>/dev/null) && [[ $id =~ ^[a-f0-9]{40}$ ]]; then break; fi
  done
  [[ $id =~ ^[a-f0-9]{40}$ ]] || die 'med does not expose a working show-node-id command'
  for i in 1 2 3 4; do
    ids[i]=$(offline "$i" "$cli" show-node-id)
    [[ ${ids[i]} =~ ^[a-f0-9]{40}$ ]] || die "invalid node$i ID"
    # Save only the public consensus key, never copy priv_validator_key or node_key.
    offline "$i" "$cli" show-validator | jq -ce 'select(.["@type"] == "/cosmos.crypto.ed25519.PubKey" and (.key | length > 0))' > "node$i.pubkey.json"
  done
  for i in 1 2 3 4; do
    conf=$homes/node$i/config
    if (( i != 1 )); then cp "$genesis" "$conf/genesis.json"; fi
    peers=''
    for j in 1 2 3 4; do
      if (( i != j )); then peers="${peers:+$peers,}${ids[j]}@node$j:26656"; fi
    done
    toml_set "$conf/config.toml" '[p2p]' persistent_peers "\"$peers\""
    toml_set "$conf/config.toml" '[p2p]' addr_book_strict false
    toml_set "$conf/config.toml" '[p2p]' allow_duplicate_ip true
    toml_set "$conf/config.toml" '[rpc]' laddr '"tcp://0.0.0.0:26657"'
    toml_set "$conf/app.toml" '' minimum-gas-prices '"0.02umec"'
    toml_set "$conf/client.toml" '' chain-id "\"$chain\""
    toml_set "$conf/client.toml" '' keyring-backend '"test"'
    toml_set "$conf/client.toml" '' node "\"tcp://127.0.0.1:${RPC_PORT:-26657}\""
  done
  # Only node1 exposes client services; all published ports bind to host loopback.
  conf=$homes/node1/config/app.toml
  toml_set "$conf" '[api]' enable true
  toml_set "$conf" '[api]' address '"tcp://0.0.0.0:1317"'
  toml_set "$conf" '[grpc]' address '"0.0.0.0:9090"'
  toml_set "$conf" '[json-rpc]' enable true
  toml_set "$conf" '[json-rpc]' address '"0.0.0.0:8545"'
  printf '%s\n' "${ids[1]}" > node1.id
  printf 'Validated v3 genesis. Network directory: %s\n' "$PWD"
}

stake_tx() {
  local response hash deadline
  response=$(live tx staking "$@" --from global_dao --chain-id "$chain" --keyring-backend test \
    --gas 1000000 --fees 20000umec --broadcast-mode sync -y -o json)
  hash=$(jq -er 'select((.code // 0 | tonumber) == 0) | .txhash | select(length > 0)' <<< "$response") || die "CheckTx: $response"
  printf 'Broadcast %s: %s\n' "$1" "$hash"
  deadline=$((SECONDS + 120))
  while (( SECONDS < deadline )); do
    if response=$(live query tx "$hash" -o json 2>/dev/null); then
      jq -e '(.code | tonumber) == 0' <<< "$response" >/dev/null || die "committed tx $hash: $response"
      return
    fi
    sleep 2
  done
  die "timed out waiting for $hash; inspect the transaction before retrying"
}

# Read canonical commits (height < tip). A valid quorum need not contain every
# validator in a single block. Count a node only if its expected consensus key
# is active AND its consensus address signed a block with that exact four-key set.
rpc_result() {
  curl -fsS --max-time 3 "$rpc/$1" | jq -ce 'if .error then error(.error | tostring) else .result // error("missing RPC result") end'
}
check_signers() {
  local keys tip height=0 commit vals sample seen='[]' deadline=$((SECONDS + signature_timeout)) last='waiting for a new block'
  keys=$(jq -sce 'map(.key) | select(length == 4 and all(.[]; type == "string" and length > 0) and (unique | length == 4))' \
    node{1,2,3,4}.pubkey.json) || die 'expected four distinct public consensus keys from init'
  while (( SECONDS < deadline )); do
    if tip=$(rpc_result status | jq -er '.sync_info.latest_block_height | tonumber | select(. > 0)'); then
      # Start at the current tip so a halted chain cannot pass from historical signatures.
      if (( height == 0 )); then height=$tip; fi
      if (( height < tip )) && commit=$(rpc_result "commit?height=$height") && vals=$(rpc_result "validators?height=$height"); then
        sample=$(jq -cne --argjson keys "$keys" --arg h "$height" --argjson c "$commit" --argjson v "$vals" '
          $c.signed_header.commit as $block |
          select($c.canonical == true and ($block.height|tostring) == $h and ($v.block_height|tostring) == $h) |
          [$block.signatures[] | select((.block_id_flag|tonumber) == 2 and (.signature|length) > 0) | .validator_address] as $signed |
          [$keys | to_entries[] | . as $node |
            ([$v.validators[] | select(.pub_key.value == $node.value and (.voting_power|tonumber) > 0)] | first) as $val |
            {node:("node" + ($node.key+1|tostring)), active:($val != null), signed:($val != null and ($signed|index($val.address)) != null)}] as $nodes |
          {total:$v.total, active:[$nodes[]|select(.active)|.node], signed:[$nodes[]|select(.signed)|.node]}'
        ) || die "invalid commit/validator set from RPC at height $height"
        if jq -e '(.total|tonumber) == 4 and (.active|length) == 4' <<< "$sample" >/dev/null; then
          seen=$(jq -c --argjson seen "$seen" '($seen + .signed) | unique' <<< "$sample")
        else
          seen='[]'
        fi
        last="height=$height $sample seen=$seen"
        if [[ $(jq 'length' <<< "$seen") == 4 ]]; then
          printf 'Four v3 validators ready: %s (RPC %s; observed node1..node4 precommits through height %s)\n' "$chain" "$rpc" "$height"
          return 0
        fi
        height=$((height + 1)); continue
      fi
    fi
    sleep 1
  done
  printf 'Consensus check: %s; next height=%s, latest=%s\n' "$last" "$height" "${tip:-unknown}" >&2
  compose ps >&2 || true
  local i
  for i in 1 2 3 4; do
    printf 'node%s: ' "$i" >&2
    compose exec -T "node$i" med status --home "$node_home" --node tcp://127.0.0.1:26657 -o json |
      jq -c '{height:(.sync_info // .SyncInfo).latest_block_height, catching_up:(.sync_info // .SyncInfo).catching_up,
        validator:(.validator_info // .ValidatorInfo | {address,voting_power})}' >&2 || true
  done
  die "four active signers not confirmed in ${signature_timeout}s; inspect '${compose_cli[*]} -f $PWD/$compose_file logs --tail=80' and $rpc/net_info"
}

start_network() {
  local chain rpc id i region operator account validators records pk actual deadline
  [[ -s node1.id && -s $genesis ]] || die 'incomplete setup: use the original initialized network directory'
  chain=$(jq -er '.chain_id' "$genesis")
  id=$(<node1.id)
  if [[ $mode != check ]]; then compose up -d; fi
  rpc="http://$(compose port node1 26657)"
  deadline=$((SECONDS + 120))
  until curl -fsS --max-time 3 "$rpc/status" 2>/dev/null | jq -e --arg chain "$chain" --arg id "$id" '
    .result | .node_info.network == $chain and .node_info.id == $id and (.sync_info.latest_block_height | tonumber) > 0' >/dev/null; do
    (( SECONDS < deadline )) || die "no matching committed block from node1; inspect ${compose_cli[*]} -f '$PWD/$compose_file' logs"
    sleep 2
  done
  if [[ $mode == check ]]; then check_signers; return; fi
  for i in 1 2 3 4; do
    region=${regions[i]}
    operator=$(compose exec -T node1 med keys show "val$i" -a --bech val --home "$node_home" --keyring-backend test)
    pk=$(<"node$i.pubkey.json")
    validators=$(live query staking validators -o json | jq -ce '.validators | arrays')
    if ! jq -e --arg op "$operator" 'any(.[]; .operator_address == $op)' <<< "$validators" >/dev/null; then
      (( i != 1 )) || die 'missing genesis validator'
      account=$(compose exec -T node1 med keys show "val$i" -a --home "$node_home" --keyring-backend test)
      stake_tx create-validator --pubkey "$pk" --moniker "node$i" --amount "${stakes[i]}umec" \
        --validator-address "$account" --region-id "$region" --commission-rate 0.10 --commission-max-rate 0.20 --commission-max-change-rate 0.01
    fi
    records=$(live query staking regions -o json | jq -ce '.region | arrays')
    if ! jq -e --arg region "$region" 'any(.[]; .regionId == $region)' <<< "$records" >/dev/null; then
      stake_tx new-region "$region" "$operator"
    fi
    actual=$(live query staking region "$region" -o json | jq -er '.region.operator_address')
    [[ $actual == "$operator" ]] || die "$region operator is $actual, expected $operator"
    printf '%s: %s (%s)\n' "node$i" "$region" "$operator"
  done
  check_signers
}

if [[ $mode == init || $mode == all ]]; then initialize; fi
if [[ $mode != init ]]; then start_network; fi
