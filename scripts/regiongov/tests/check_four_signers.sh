#!/usr/bin/env bash
# Replay Comet RPC locally. No containers, real keys, network calls or signing.
set -euo pipefail
script="$(dirname "$0")/../setup_4validator_v3.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export WORK_DIR="$tmp/network" PATH="$tmp/bin:$PATH"
mkdir -p "$WORK_DIR/nodes/hub-nodes/node1/config" "$tmp/bin"
printf '{"chain_id":"test"}\n' > "$WORK_DIR/nodes/hub-nodes/node1/config/genesis.json"
printf 'local-id\n' > "$WORK_DIR/node1.id"
printf 'services: {}\n' > "$WORK_DIR/compose.yaml"
for i in 1 2 3 4; do printf '{"key":"key%s"}\n' "$i" > "$WORK_DIR/node$i.pubkey.json"; done
cat > "$tmp/bin/docker-compose" <<'MOCK'
#!/usr/bin/env bash
set -eu
if [[ $1 == version ]]; then [[ ${PLUGIN_ONLY:-0} == 0 ]] && printf '2.30.0\n'; exit; fi
[[ $1 == -p && $2 == regiongov-v3-* && $3 == -f && $4 == "${MANIFEST:-compose.yaml}" ]] || exit 2
shift 4
case "$1" in
  port) printf '127.0.0.1:19999\n' ;;
  ps) : ;;
  exec) [[ $* == *'med status '* ]] && printf '{}\n' ;;
  *) printf 'unexpected Compose operation: %s\n' "$*" >&2; exit 2 ;;
esac
MOCK
cat > "$tmp/bin/docker" <<'MOCK'
#!/usr/bin/env bash
set -eu
[[ $1 == compose && ${PLUGIN_ONLY:-0} == 1 ]]; shift
if [[ $1 == version ]]; then printf 'Docker Compose version v2.30.0\n'; else exec docker-compose "$@"; fi
MOCK
cat > "$tmp/bin/curl" <<'MOCK'
#!/usr/bin/env bash
set -eu
case ${!#} in
  */status)
    tip=$(<"$WORK_DIR/tip"); printf '%s\n' "$((tip + 1))" > "$WORK_DIR/tip"
    jq -n --arg h "$tip" '{result:{node_info:{id:"local-id",network:"test"},sync_info:{latest_block_height:$h}}}' ;;
  */commit\?height=*)
    h=${!#}; h=${h##*=}; absent=$((2 + h % 2)); [[ ${SILENT_NODE4:-0} != 1 ]] || absent=4
    jq -n --arg h "$h" --argjson a "$absent" '{result:{canonical:true,signed_header:{commit:{height:$h,
      signatures:[range(1;5) | if . == $a then {block_id_flag:1} else {block_id_flag:2,signature:"sig",validator_address:("addr"+tostring)} end]}}}}' ;;
  */validators\?height=*)
    h=${!#}; h=${h##*=}
    jq -n --arg h "$h" '{result:{block_height:$h,total:"4",validators:[range(1;5) |
      {address:("addr"+tostring),pub_key:{value:("key"+tostring)},voting_power:"10"}]}}' ;;
  *) exit 1 ;;
esac
MOCK
chmod +x "$tmp/bin/"*
printf '10\n' > "$WORK_DIR/tip"
# Each commit lacks one signer; all four do sign within two canonical commits.
bash "$script" check
mv "$WORK_DIR/compose.yaml" "$WORK_DIR/docker-compose.yml"
PLUGIN_ONLY=1 MANIFEST=docker-compose.yml bash "$script" check
# Four active keys alone are insufficient: a node that never signed must time out.
if MANIFEST=docker-compose.yml SILENT_NODE4=1 SIGNATURE_TIMEOUT=3 bash "$script" check > "$tmp/log" 2>&1; then
  printf 'check passed despite missing node4 signatures\n' >&2; exit 1
fi
grep -q 'four active signers not confirmed' "$tmp/log"
printf 'Compose selection and consensus signer checks passed.\n'
