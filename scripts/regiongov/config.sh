#!/usr/bin/env bash
# All accounts and queries use ./nodes/hub-nodes/node1.
MED_BIN=${MED_BIN:-med}
DAO_KEY=${DAO_KEY:-global_dao}
OPERATOR_KEY=${OPERATOR_KEY:-val4}
# Only country operators vote: val1 (me_earth) and val2 (experience_region) are excluded.
VOTER_KEYS=${VOTER_KEYS:-"val3 val4"}
REGION_ID=${REGION_ID:-chn}
# Public test identity only. Enter the test mnemonic interactively; never store it here.
EXPECTED_OPERATOR_ADDRESS=${EXPECTED_OPERATOR_ADDRESS:-me1u0s2z64yqdxpnxwjry95z5kqgl89kh90uhkcns}
FUND_AMOUNT=${FUND_AMOUNT:-1000000000umec}
# Optional: two or more test account addresses, space separated. If empty, run.sh
# derives two public test addresses at HD indices 21-22 (val1-val4 use 11-14).
# Both equity treasury tests need at least three signing accounts; their
# default uses indices 21, 22, 24 in an isolated temporary test keyring. Explicit
# addresses must have signing keys in the configured keyring. Both fund each
# account with FUND_AMOUNT from DAO_KEY and restore chn's equity list on success.
# test_equity_treasury_proposal_pass withdraws 10umec from chn to its operator. The
# other equities vote YES; OPERATOR_KEY (the chn operator) and DAO_KEY must also
# vote YES, outside the equity percentage count.
EQUITY_ADDRESSES=${EQUITY_ADDRESSES:-}
# Optional overrides; empty values preserve med's local client configuration.
CHAIN_ID=${CHAIN_ID:-}
NODE=${NODE:-}
KEYRING_BACKEND=${KEYRING_BACKEND:-}
GAS=${GAS:-auto}
GAS_ADJUSTMENT=${GAS_ADJUSTMENT:-1.5}
# Expected permission failures must reach DeliverTx, not stop in gas simulation.
REJECT_GAS=${REJECT_GAS:-1000000}
# Cross-region rejection test: chn equities cannot withdraw/vote for this treasury.
# Defaults to the other country in setup_4validator.sh; it must have >=10umec.
# Uses the foreign operator as the non-signing receiver, restores chn's equity list on
# success, and waits for REJECTED with DAO YES but no valid operator ballots.
OTHER_REGION_ID=${OTHER_REGION_ID:-ind}
FEES=${FEES:-}
GAS_PRICES=${GAS_PRICES:-}
# The chain requires at least 20000umec; keep explicit gas-price overrides usable.
if [[ -z $FEES && -z $GAS_PRICES ]]; then FEES=20000umec; fi
TX_TIMEOUT=${TX_TIMEOUT:-180}
POLL_INTERVAL=${POLL_INTERVAL:-2}
# Optional second region for testing batch region freeze (must initially be unfrozen).
SECOND_REGION_ID=${SECOND_REGION_ID:-}
# Optional replacement validator operator address (mevaloper...). If empty, run.sh
# recovers a public test signing key into RESULT_DIR/derived-keys (backend: test).
# Default index 23 is separate from validators (11-14) and equities (21,22,24,25).
# If already used on-chain, choose another unused index, e.g. NEW_OPERATOR_INDEX=26,
# or provide NEW_OPERATOR explicitly (no key is recovered for an explicit address).
# A successful replacement is not rolled back. Retain/fund its key and update
# OPERATOR_KEY/VOTER_KEYS for later runs. Never use these public keys for real funds.
NEW_OPERATOR_INDEX=${NEW_OPERATOR_INDEX:-23}
NEW_OPERATOR=${NEW_OPERATOR:-}
