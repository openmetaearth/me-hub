# ME Hub 
![license](https://img.shields.io/github/license/openmetaearth/me-hub)
![Go](https://img.shields.io/badge/go-1.24.11-blue.svg)
![issues](https://img.shields.io/github/issues/openmetaearth/me-hub)

## Overview

Welcome to the ME Hub, the **Settlement Layer of the ME protocol**.

This guide will walk you through the steps required to set up and run a ME Hub full node.

For the v3 / v2.0.18 integration baseline, upgrade ordering, validation results,
and remaining release checks, see the [integration acceptance record](docs/v3-v2.0.18-integration.md).

## Table of Contents

- [ME Hub](#ME-hub)
  - [Region governance transactions](#region-governance-transactions)
  - [Prerequisites](#prerequisites)
  - [Installation](#installation)
  - [Initializing `med`](#initializing-med)
  - [Running the Chain](#running-the-chain)
    - [Checking application state retention](#checking-application-state-retention)
  - [Bootstrapping liquidity pools](#bootstrapping-liquidity-pools)
  - [Adding incentives](#adding-incentives)
    - [Creating incentives streams](#creating-incentives-streams)
    - [Locking tokens](#locking-tokens)
    - [check rewards](#check-rewards)
  - [Debugging Container](#debugging-container)
  - [Developer](#developer)
    - [Setup push hooks](#setup-push-hooks)

## Region governance transactions

### Start a fresh v3 four-validator testnet

Use [setup_4validator_v3.sh](scripts/regiongov/setup_4validator_v3.sh) from the repo root with Bash, Docker Compose v2 or newer, `jq`, `curl`, and a **local image built from the v3 branch**. The script prefers `docker-compose` and otherwise uses `docker compose`; use the same spelling for the manual commands below. For example, if the image is tagged `med:v3-local`:

```bash
MED_IMAGE=med:v3-local bash scripts/regiongov/setup_4validator_v3.sh init
bash scripts/regiongov/setup_4validator_v3.sh start
(cd regiongov-v3 && docker-compose ps)
```

`all` (the default) runs both steps. `init` writes `docker-compose.yml` and uses temporary containers to validate genesis; it does not start validators. `start` runs Compose `up -d`, waits for block production, and registers only missing validators and regions using the test DAO. It verifies that the four expected consensus keys are active and that each signed at least one new canonical commit; the signatures need not all be in the same block. `check` runs only this read-only consensus check. For an existing setup, keep the same `WORK_DIR`: both commands reuse the original `compose.yaml` if present. `SIGNATURE_TIMEOUT` sets the observation window (default 120 seconds). The mappings are `val1=me_earth`, `val2=experience_region`, `val3=ind`, `val4=chn`. Genesis generation, signing and the four nodes use the same local image; no host `med` is needed for setup.

This creates a **new chain**, not a v2 upgrade. `init` refuses an existing `WORK_DIR` (default `./regiongov-v3`); it does not move old node data or replace the current directory's Compose file. Set `RPC_PORT`, `GRPC_PORT`, `API_PORT`, and `EVM_PORT` at init if the defaults (26657, 9090, 1317, 8545) are in use. All four host ports bind to loopback. Keys are fresh by default and stored in a plaintext test keyring. To reproduce the legacy test identities, pass `TEST_MNEMONIC_FILE` pointing to the **public test mnemonic only**. Never use real keys or funds.

```bash
# Run the read-only integration case against this network with a host v3 med.
(cd regiongov-v3 && bash ../scripts/regiongov/run.sh test_queries)
# Diagnose a startup failure, or stop the network without deleting its data.
bash scripts/regiongov/setup_4validator_v3.sh check
(cd regiongov-v3 && docker-compose logs --tail=80)
(cd regiongov-v3 && docker-compose down)
```

### Binary integration tests

The scripts in `scripts/regiongov/` invoke the installed `med` binary directly.
Account lookups, transactions and chain queries use `--home ./nodes/hub-nodes/node1`
(relative to the working directory); public test-key derivation uses an isolated
keyring under the case's result directory.
They require Bash and `jq`. Edit `scripts/regiongov/config.sh` or override its
values through environment variables. Defaults are `DAO_KEY=global_dao`,
`OPERATOR_KEY=val4`, and `REGION_ID=chn`. Ordinary equity cases derive two public
test addresses (HD indices 21–22) when `EQUITY_ADDRESSES` is empty, or accept at
least two space-separated test addresses. `MED_BIN` can select another prebuilt
binary; scripts never compile or install it.

```bash
# Read-only queries and offline binary validation (no broadcast).
./scripts/regiongov/queries.sh
./scripts/regiongov/negative.sh
# Offline signing-key recovery regressions (isolated public test keyrings only).
bash ./scripts/regiongov/run_test.sh
./scripts/regiongov/queries.sh proposal 1
./scripts/regiongov/queries.sh action 1
# Pass any other regiongov query and its flags directly.
./scripts/regiongov/queries.sh proposals --status rejected --kind treasury

# List commands (also the default when no arguments are given).
./scripts/regiongov/run.sh
# Validators and regions must already exist; setup_4validator.sh creates them.
# Run one case; explicitly unfreeze after the region freeze case.
./scripts/regiongov/run.sh test_freeze_region
./scripts/regiongov/run.sh test_unfreeze_region
EQUITY_ADDRESSES="me1... me1..." ./scripts/regiongov/run.sh test_submit_freeze_equity
./scripts/regiongov/run.sh test_submit_treasury_proposal
./scripts/regiongov/run.sh test_vote
# IND/CHN operators plus DAO vote YES; wait for the on-chain voting period.
./scripts/regiongov/run.sh test_treasury_proposal_pass
# Real operator ballots reach 51%; DAO NO rejects only at voting expiry.
./scripts/regiongov/run.sh test_treasury_proposal_51pass_daoveto
./scripts/regiongov/run.sh test_treasury_proposal_51pass_daoyes
./scripts/regiongov/run.sh test_replaceoperator_proposal_51pass_daoveto
# Run successful operator replacement LAST: it changes the key needed later.
./scripts/regiongov/run.sh test_replaceoperator_proposal_51pass_daoyes
# Alternatively, explicitly opt into the ordered suite (stops on first failure).
# Do not run it immediately after the successful replacement above without
# updating signing keys, funding and the replacement address/index as described below.
# ./scripts/regiongov/run.sh all
```

Each case can be selected independently, provided the configured keys, balances
and starting state are correct. Setup/cleanup may send additional transactions.
Successful equity cases restore the original membership; region freeze/unfreeze
cases leave the requested state (the ordered suite pairs them). The basic submit
and vote cases cast DAO NO and **wait for voting expiry and REJECTED** as cleanup:
NO does not cancel a proposal immediately. Each case has an isolated result
directory and prints `PASS` on success; command errors stop execution without
blind rollback. Region freeze tests need only the DAO key and region IDs;
operator-electorate proposal/vote tests do not require equity addresses, and
`test_queries` requires neither signing keys nor equity configuration. Pass
exactly one command name; no arguments only lists commands.

The live suite exercises all 11 transaction commands: equity membership update
and approval, batch freeze rejection and approval, batch unfreeze approval,
immediate DAO equity freeze/unfreeze, region freeze/unfreeze, both proposal
kinds and voting. It checks committed transaction codes and queries resulting
state. Operator-electorate cases default to `VOTER_KEYS="val3 val4"` (IND and
CHN; me_earth/experience_region are excluded from voting and tally). All voters
must be eligible and funded for transaction fees. Set `SECOND_REGION_ID` to
exercise multi-region batches.

The `*_51pass_daoveto` and `*_51pass_daoyes` cases require
`pass_threshold_percent=51` and cast the smallest whole number of distinct,
snapshotted operator YES ballots needed to reach it. DAO approval does not count
toward 51%. Each case casts one DAO ballot and checks that an attempt to change
it returns `ErrAlreadyVoted` without changing the ballot or closing voting. At
expiry DAO NO yields `REJECTED`, whereas DAO YES with the threshold met yields
`PASSED`. The operator cases verify no replacement during voting, then the
unchanged operator on rejection or the exact new operator on passage.

`NEW_OPERATOR` must differ from the current on-chain operator. Replacement
proposals are submitted by DAO, so they do not require `OPERATOR_KEY` to match
the current operator; the actual voting keys must still belong to the proposal's
electorate snapshot. By default `recover_test_key` saves a signing key named
`regiongov-operator-23` under `RESULT_DIR/derived-keys` (backend `test`), and reads
its validator address with `keys show --bech val`. The script prints the keyring
path; `new-operator-key.json` contains the public key information. With `all`, the
key is retained in the printed preflight result directory. No node keys are
overwritten. An explicit `NEW_OPERATOR` uses that address without recovering a key.

A successful replacement is **not rolled back**. Retain and fund the new signing
key, update `OPERATOR_KEY` / `VOTER_KEYS` and choose an unused replacement before
another run. HD index 23 is deterministic, not fresh; if it is already used,
select another unused index, for example:

```bash
NEW_OPERATOR_INDEX=26 ./scripts/regiongov/run.sh test_replaceoperator_proposal_51pass_daoyes
```

Changing the replacement index does not fix stale voting keys: `VOTER_KEYS` must
still contain eligible operators with signing keys in the configured keyring.
Never use these public test identities for real funds. `all` stops on the first
failure and puts the successful DAO YES replacement last to preserve earlier
cases' signing keys. The older `test_operator_proposal_pass` remains a standalone
command but is deliberately omitted from `all`: its successful replacement is
covered by that final case, avoiding a second replacement with obsolete keys.

Basic and 51%-threshold treasury payloads request **10umec for DAO**. The treasury
must already be funded; the runner never changes governance parameters, funds a
treasury or starts/restarts nodes. The ordinary treasury pass, 51%-threshold DAO
YES and equity treasury pass cases each withdraw 10umec (30umec total in `all`).
Provide enough spendable funds for sequential cases and the equity percentage
cap; rejected proposals transfer nothing, but treasury rewards may still accrue.
Existing equity treasury cases also fund each signing equity from DAO using
`FUND_AMOUNT` (default `1000000000umec`); those transfers and fees remain.

`NODE`, `CHAIN_ID`, `KEYRING_BACKEND`, `FEES` or `GAS_PRICES` can override local
settings. `GAS` defaults to `auto`; when neither `FEES` nor `GAS_PRICES` is set,
the script supplies `20000umec` in fees. Voting duration uses the current
`min_voting_period` parameter without modifying it; even cleanup waits may take
an hour with a 3600-second period. The wait budget is the voting period plus
`TX_TIMEOUT`, not `TX_TIMEOUT` alone. Allow time for all committed transactions,
including rejected duplicate-vote attempts. Failed JSON assertions print the
actual response, including transaction error codes and logs. A broadcast timeout
is never automatically retried, because the transaction may already have committed.

Use a dedicated non-DAO country-region operator with funds for fees. All target
regions/addresses must initially be unfrozen, and the test region must have no
pending actions. Do not run concurrent writers. On success transaction fees,
funding transfers, treasury payouts, proposal/action history, explicit unfrozen
records and successful operator replacements remain. On failure inspect the
printed result directory (original state, transaction hashes and responses),
resolve pending actions and any still-voting proposals, and restore state manually
before rerunning. Validators and regions are created by
`scripts/regiongov/setup_4validator.sh`, not this runner. `all` checks the replacement
address/current operator up front, but does not globally preflight every balance
or pending action; configure the prerequisites before running a case.


All region governance messages are available under `med tx regiongov`. Append
`--from <key> --chain-id <chain-id>` to each command. The signer supplies the
proposer, voter, or authority; authority operations still require DAO permission
on chain. Add `--generate-only` to inspect an unsigned transaction without broadcasting.
For both `TreasuryWithdrawPayload` and `ReplaceRegionOperatorPayload`, the DAO
can vote `yes` or `no` **once per proposal**, strictly before `voting_end_time`.
A repeated vote or change while voting is open returns `ErrAlreadyVoted`.
Neither YES nor NO ends voting early: the proposal remains
`PROPOSAL_STATUS_VOTING`, with `dao_vote` recording `DAO_VOTE_YES` or `DAO_VOTE_NO`.
At the deadline, DAO NO or no DAO ballot rejects the proposal without executing
it. DAO YES permits passage only if the counted electorate meets
`pass_threshold_percent`; equity withdrawals also require the snapshotted
region operator's YES. A successful tally executes the payload at expiry; an
execution error yields `PROPOSAL_STATUS_FAILED`, not `PASSED`. Votes at or after
the deadline, or after finalization, are rejected. Ordinary electors still
cannot change an already cast ballot.

`electors[].operator`, `proposal.required_operator`, and `MsgVote.voter` use ordinary
account addresses (`me1…`). An operator's ballot account has the same address bytes
as the staking operator. `required_operator` is fixed when the proposal is submitted;
operator replacements do not change that approver. Legacy valoper proposal values
remain readable; proposal writes normalize the approver to an account address.
The v3 binary does not register a v2.0.18 or v2.0.18.rc1 upgrade handler: it expects
mainnet to have completed the v2.0.18 upgrade before upgrading to v3.
The staking `Region.OperatorAddress` and replacement `new_operator` retain
validator operator addresses (`mevaloper1…`).

```sh
med tx regiongov submit-proposal proposal.json
med tx regiongov vote <proposal-id> yes # or no; submitting does not cast a vote
med tx regiongov submit-equity-update <region-id> <address1> <address2>
med tx regiongov submit-freeze-equity <region-id> <address> [address ...]
med tx regiongov submit-unfreeze-equity <region-id> <address> [address ...]
med tx regiongov approve-pending-action <action-id>
med tx regiongov reject-pending-action <action-id>
med tx regiongov freeze-region <region-id> [region-id ...]
med tx regiongov unfreeze-region <region-id> [region-id ...]
med tx regiongov freeze-equity <region-id> <address>
med tx regiongov unfreeze-equity <region-id> <address>
```

`freeze-region` and `unfreeze-region` accept one or more region IDs. Their messages
use `region_ids` (a JSON array) instead of the former `region_id` string. Empty
lists, empty IDs, and duplicate IDs (case-insensitive) are rejected. All regions
must exist before any state is changed; each affected region emits its own event.

`submit-equity-update` replaces the entire equity list after approval. Omit all
addresses to request clearing the list. The `submit-*-equity` commands request
approval; `freeze-equity` and `unfreeze-equity` are immediate authority operations.
`submit-freeze-equity` and `submit-unfreeze-equity` accept a nonempty list of
addresses in the same region and create one pending action for the entire batch.
Their message field is `addresses` (a JSON array), replacing `address`. Invalid,
duplicate, non-equity addresses or incompatible freeze states reject the whole
request without creating an action. DAO approval applies the entire batch;
rejection applies none. Each submitted address emits an event with the same action ID.
The immediate DAO commands still accept a single address.

A treasury proposal JSON file supports withdrawals from multiple regions:

```json
{
  "kind": "PROPOSAL_KIND_TREASURY_WITHDRAW",
  "title": "Regional budget",
  "summary": "Withdraw funds for regional operations",
  "voting_period": "3600",
  "treasury": {
    "withdrawals": [
      {
        "region_id": "<region-id>",
        "receiver": "<account-address>",
        "amount": [{"denom": "umec", "amount": "1000000"}]
      }
    ]
  }
}
```

For an operator replacement, use this format instead:

```json
{
  "kind": "PROPOSAL_KIND_REPLACE_REGION_OPERATOR",
  "title": "Replace regional operator",
  "summary": "Appoint a new operator",
  "voting_period": "3600",
  "replace_operator": {
    "region_id": "<region-id>",
    "new_operator": "<validator-operator-address>"
  }
}
```

Replace the placeholders with actual IDs and addresses. `voting_period` is in
seconds and must be at least the current `min_voting_period` parameter (query it
with `med query regiongov params`). Do not supply both payloads. Any `proposer`
in the file is replaced by `--from`.

## Prerequisites

- [Go (v1.24.11 or above)](https://go.dev/doc/install)

## Installation

Clone `me-hub`:

```sh
git clone https://github.com/openmetaearth/me-hub.git
cd me-hub
make install
```

Check that the med binaries have been successfully installed:

```sh
med version
```

If the med command is not found an error message is returned,
confirm that your [GOPATH](https://go.dev/doc/gopath_code#GOPATH) is correctly configured by running the following command:

```sh
export PATH=$PATH:$(go env GOPATH)/bin
```

## Initializing `med`

- Using the setup script:

  This method is preferred as it preconfigured to support [running rollapps locally](https://github.com/openmetaearth/rollapp)

  ```sh
  bash scripts/setup_local.sh
  ```

- Manually:

  First, set the following environment variables:

  ```sh
  export CHAIN_ID="mechain_2404-1"
  export KEY_NAME="hub-user"
  export MONIKER_NAME="local"
  ```

  Second, create genesis and init ME chain:

  ```sh
  med init "$MONIKER_NAME" --chain-id "$CHAIN_ID"
  ```

  Third, set parameters to ensure denom is umec:

  ```sh
  bash scripts/set_params.sh
  ```

  Then, add genesis account and provide token to the account:

  ```sh
  med keys add "$KEY_NAME" --keyring-backend test
  med add-genesis-account "$(med keys show "$KEY_NAME" -a --keyring-backend test)" 1000umec
  med gentx "$KEY_NAME" 670mec --chain-id "$CHAIN_ID" --keyring-backend test
  med collect-gentxs
  ```

## Running the Chain

Now start the chain!

```sh
med start
```

You should have a running local node!

### Checking application state retention

Use a `med` build with these queries on both the client and the target node. Query each node's own RPC address, not a load balancer. CometBFT's `/status` reports the oldest **block**, which can differ from the oldest queryable **application state**.

```sh
RPC=http://127.0.0.1:26657
med q node pruning --node "$RPC" -o json
med q node pruning --detail --node "$RPC" -o json
med q node state-available 10000000 --node "$RPC" -o json
```

- Check `detection.check_success` first. A failed refresh preserves the last good heights; `detection.last_success_at` is their Unix timestamp, or zero if no scan has succeeded. `pruning` reports the effective **current** strategy, `keep_recent` and `interval`. Switching to `nothing` does not recover old states.
- `earliest_available_height` is the oldest height the scan could load. The scan uses binary search and spot checks, not a full history walk. `earliest_continuous_height` and `retained_height_count` estimate a contiguous range ending at `latest_height`. Sparse histories can hide older versions or holes. If `detection.gap_detected` is true, both estimates are zero (unknown). A store listed by `--detail` may start later because an upgrade added it.
- For a specific height, use `state-available HEIGHT` **without** `--height`. This bypasses the cache. `future_height` means the node has not reached that height. `version_not_available` means the state could not be loaded as an existing version; the node may have pruned it or started from a snapshot. Neither the range nor a missing version proves what the node deleted.

With REST or gRPC enabled, the same queries are available at:

| REST (GET) | gRPC |
| --- | --- |
| `/mehub/node/v1/pruning` (optional `?detail=true`) | `metaearth.node.v1.Query/Pruning` |
| `/mehub/node/v1/state_available/{height}` | `metaearth.node.v1.Query/StateAvailable` |

The SDK node service also reports the cached estimate in `earliest_store_height` at `/cosmos/base/node/v1beta1/status` (zero if unknown). Range queries, status and metrics share a cache. The first request or scrape after expiry refreshes it; there is no periodic scan on idle nodes. The default is one minute, adjustable with `med start --pruning-check-interval 60s`.

**Prometheus:** in the existing `[instrumentation]` section of `config.toml`, set `prometheus = true`. Restrict the listener to your monitoring network. Scrape each node separately and distinguish nodes by the Prometheus `instance` label. To check the default port locally:

```sh
curl -fsS http://127.0.0.1:26660/metrics | grep '^mehub_app_'
```

Track `mehub_app_earliest_available_height`, `mehub_app_latest_height` and `mehub_app_retained_height_count` per node. Check `mehub_app_pruning_check_success` and `mehub_app_pruning_last_success_timestamp_seconds` before using them. Height metrics are absent until a successful scan. If `mehub_app_pruning_gap_detected` is 1, the continuous-height and count metrics are omitted. Nodes already serving SDK Prometheus telemetry can also use the API server's `/metrics?format=prometheus` endpoint.

## Bootstrapping liquidity pools

To bootstrap the `GAMM` module with pools:

```sh
sh scripts/pools/pools_bootstrap.sh
```

## Adding incentives

### Creating incentives streams

After creating the pools above, we create 2 incentive streams through gov:

```sh
sh scripts/incentives/fund_incentives.sh
```

Wait for the gov proposal to pass, and validate with:

```sh
med q streamer streams
```

### Locking tokens

To get incentives, we need to lock the LP tokens:

```sh
sh scripts/incentives/lockup_bootstrap.sh
```

validate with:

```sh
med q lockup module-balance
```

### check rewards

Every minute a share of the rewards will be distributed!

validate with:

```sh
med q incentives active-gauges

# alternatively, watch the outpup - you will see the "amount" change every minute
#  watch -n1 -d "med q incentives active-gauges --output json | jq '.data[] | { "id": .id, "coins": .coins } '"
```

## Debugging Container

Pre-requisite:
 Install [Docker](https://docs.docker.com/get-docker/)
 Install [VSCode](https://code.visualstudio.com/)
 Install [VSCode Go extension](https://marketplace.visualstudio.com/items?itemName=golang.go)
 Install [Delve](https://github.com/go-delve/delve)

To debug, you can use the following command to run the debug container:

```sh
make docker-run-debug
```

Then you can run the debugger with the following config for `launch.json` in VSCode:

```json
{
    "version": "0.2.0",
    "configurations": [
        {
            "name": "ME Debug Container",
            "type": "go",
            "request": "attach",
            "mode": "remote",
            "port": 4000,
            "host": "127.0.0.1",
            "debugAdapter": "legacy" // To be remove in the future after https://github.com/golang/vscode-go/issues/3096 is fixed
        }
    ]
}
```

After that, you can run the debugger and set breakpoints in the code.

Example: 

Add breakpoint to `ctx` in `x/eibc/keeper/grpc_query.go` :

```go
func (q Querier) Params(goCtx context.Context, req *types.QueryParamsRequest) (*types.QueryParamsResponse, error) {
	if req == nil {
		return nil, status.Error(codes.InvalidArgument, "invalid request")
	}
	ctx := sdk.UnwrapSDKContext(goCtx)

	return &types.QueryParamsResponse{Params: q.GetParams(ctx)}, nil
}
```

Open your browser and go to `http://localhost:1318/openmetaearth/me-hub/eibc/params` and you will see debugger stop and print the value at the breakpoint.

### Setup push hooks

To setup push hooks, run the following command:

```sh
./scripts/setup_push_hooks.sh
```
