# Schedule software upgrades by block time

`wupgrade` schedules upgrades; the standard `x/upgrade` module runs them. Once governance approves a target time `T`, the first block whose header timestamp is at or after `T` is the **trigger block**, `H`. The old binary processes `H`. At the end of that block, `wupgrade` schedules a standard height-based upgrade for `H+1`. The new binary processes `H+1`.

The trigger uses the block timestamp, not the node's local clock. If the chain stops producing blocks, the plan waits until block production resumes. The target time is not a deadline for switching binaries or completing the upgrade.

## Enable time-based upgrades

- **Upgrading from v3 RC1 to RC2:** Submit a standard height-based software upgrade with the exact plan name `v3.0.0.rc2`. RC1 cannot schedule its own replacement by time. At the chosen height, switch to the RC2 binary (Cosmovisor: `cosmovisor/upgrades/v3.0.0.rc2/bin/med`). The RC2 upgrade adds the `wupgrade` store and initializes the module; `enable-time-upgrades` is not a registered plan. Do not start RC2 against the old database before the upgrade height.
- **Chains that already have `wupgrade`:** If the store already exists (including from genesis), the `v3.0.0.rc2` upgrade preserves it rather than adding it again.
- **Existing v2 chain:** First complete the v2-to-v3 upgrade with the original v3 release. Then follow the steps for an existing v3 chain.
- **New chain:** If the module is included at genesis, no activation upgrade is needed.

For each subsequent time-based upgrade, distribute the new `med` binary with the matching upgrade handler **before `T`**, but keep the old binary running. If you use Cosmovisor, stage the new binary in the directory for that upgrade name. Do not wait for the exact height to be published: once `H` is committed, the very next block requires the new binary.

Height-based proposals remain available. Use one if an IBC counterparty needs to coordinate the upgrade height and proofs in advance.

## Rehearse on a private chain already running RC2

Use [test_time_upgrade.sh](../../scripts/test_time_upgrade.sh) from the repository root with `bash`, `jq`, Python 3.7+ and a host `med` binary with `wupgrade` support. Set `NODE_HOME` to the validator home containing the test keyring and `NODE` to its RPC endpoint. The script does not manage containers. Replace the example name with the **next binary's actual handler name** and the time with a future instant comfortably beyond the voting period.

```bash
drill() { bash scripts/test_time_upgrade.sh "$@"; }
NAME=vNEXT
T='2030-06-01 16:30:00 +08:00'
drill preview "$NAME" "$T"       # read-only: inspect target_time, not height
drill propose "$NAME" "$T"       # broadcasts; note the proposal_id
# Set ID to that proposal_id, then:
drill vote "$ID" "$NAME" "$T" val1 val2 val3 val4
drill pending "$NAME" "$T"       # after governance passes, before the trigger
drill wait-halt "$NAME"           # checks this node's data/upgrade-info.json only
# Switch all halted validators through their original supervisor; retain node data.
drill verify "$NAME" "$T"        # after the new binary commits past the applied height
```

`verify` uses the retained block headers and the `time_upgrade_resolved` event to check the time crossing and the actual applied height. For a test without a node or keys, run `bash scripts/tests/time_upgrade_mock.sh`.

## Submit a proposal

Save the template below as `proposal.json`. Replace the upgrade name, target UTC time, and deposit (amount and denomination). For `authority`, use the address returned by `GET /cosmos/upgrade/v1beta1/authority`, **not** the proposer's address.

**`target_time` must be strictly later than `voting_end_time`.** At submission, governance checks the block time plus the regular or expedited voting period. If the minimum deposit is reached later, governance rejects the deposit if voting would end at or after the target. Leave time for transaction inclusion, block delays and deployment: the target must still be in the future when governance executes the proposal. An expedited vote that converts to a regular vote may outlast the original target.

[upgrade-v3.sh](../../scripts/upgrade-v3.sh) reserves an extra 30 seconds for transaction inclusion (`UPGRADE_COMMIT_BUFFER_SECONDS`), not for deployment. This buffer is a client-side precaution, not a consensus rule.

```json
{
  "messages": [
    {
      "@type": "/metaearth.wupgrade.MsgScheduleTimeUpgrade",
      "authority": "<governance-module-address>",
      "plan": {
        "name": "vNEXT",
        "target_time": "2030-06-01T04:00:00Z",
        "info": ""
      }
    }
  ],
  "metadata": "",
  "deposit": "<deposit-amount-and-denom>",
  "title": "Upgrade to vNEXT",
  "summary": "Schedule vNEXT for the block after the target block time is reached.",
  "expedited": false
}
```

The `info` string is copied unchanged into the height-based plan. Submit the proposal with:

```sh
med tx gov submit-proposal proposal.json --from <proposer-account> --chain-id <chain-id>
```

## Cancel or reschedule

To cancel a pending time-based plan, submit a governance proposal with the following `messages` array. The `name` must match the pending plan. To reschedule, put the cancellation first and the new scheduling message second in the same proposal.

```json
[
  {
    "@type": "/metaearth.wupgrade.MsgCancelTimeUpgrade",
    "authority": "<governance-module-address>",
    "name": "vNEXT"
  }
]
```

## Query the plan

| When | REST query | What to check |
| --- | --- | --- |
| After proposal execution, before `H` is committed | `GET /metaearth/wupgrade/pending` | The pending plan and its target time |
| After `H` is committed, before the upgrade runs | `GET /cosmos/upgrade/v1beta1/current_plan` | The resolved height (`H+1`); the pending time-based plan has been cleared |
| After the upgrade | `GET /cosmos/upgrade/v1beta1/applied_plan/vNEXT` | The height at which the named upgrade ran |

## Conflicts and events

Only one time-based plan can be pending. **A standard height-based plan takes precedence:**

- If a height-based plan already exists, `wupgrade` rejects a new time-based plan.
- If a height-based plan appears while a time-based plan is pending, `wupgrade` keeps the height-based plan, clears the time-based plan at `EndBlock`, and emits `time_upgrade_superseded`. Cancelling the height-based plan later does not restore the time-based plan.
- The standard height-based cancellation message does not cancel a pending time-based plan. Use `MsgCancelTimeUpgrade` before conversion.

Watch for `time_upgrade_scheduled` when governance schedules a plan, `time_upgrade_cancelled` when governance cancels it, and `time_upgrade_resolved` when `wupgrade` assigns the upgrade height.

**Do not switch binaries early.** While a time-based plan is pending, `wupgrade` rejects a binary that already has the target upgrade handler during `PreBlock`. The old binary must commit `H` first. Before the proposal passes there is no pending plan, so this check cannot detect an early switch.
