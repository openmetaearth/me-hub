# Schedule software upgrades by block time

`wupgrade` schedules upgrades; the standard `x/upgrade` module runs them. Once governance approves a target time `T`, the first block whose header timestamp is at or after `T` is the **trigger block**, `H`. The old binary processes `H`. At the end of that block, `wupgrade` schedules a standard height-based upgrade for `H+1`. The new binary processes `H+1`.

The trigger uses the block timestamp, not the node's local clock. If the chain stops producing blocks, the plan waits until block production resumes. The target time is not a deadline for switching binaries or completing the upgrade.

## Enable time-based upgrades

- **Existing chain without `wupgrade`:** Submit a standard height-based software upgrade with the exact plan name `v2.0.20`. The old binary cannot schedule this first upgrade by time. At the upgrade height, switch to the new binary (Cosmovisor: `cosmovisor/upgrades/v2.0.20/bin/med`). The upgrade adds the `wupgrade` store and initializes the module. Do not open the old database with the new binary before the upgrade height.
- **New chain:** If `wupgrade` is initialized at genesis, do not schedule the activation upgrade.

For each subsequent time-based upgrade, distribute the new `med` binary with the matching upgrade handler **before `T`**, but keep the old binary running. If you use Cosmovisor, stage the new binary in the directory for that upgrade name. Do not wait for the exact height to be published: once `H` is committed, the very next block requires the new binary.

Height-based proposals remain available. Use one if an IBC counterparty needs to coordinate the upgrade height and proofs in advance.

## Submit a proposal

Save the template below as `proposal.json`. Replace the upgrade name, target UTC time, and deposit (amount and denomination). For `authority`, use the address returned by `GET /cosmos/upgrade/v1beta1/authority`, **not** the proposer's address. The target time must still be in the future **when governance executes the proposal**, not just when it is submitted.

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
  "summary": "Schedule vNEXT for the block after the target block time is reached."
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

Use `med query wupgrade pending` to check for a pending time plan and `med query upgrade plan` to see a resolved height plan.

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

**Do not switch binaries early.** While a time-based plan is pending, `wupgrade` rejects a binary that already has the target upgrade handler during `BeginBlock`. The old binary must commit `H` first. Before the proposal passes there is no pending plan, so this check cannot detect an early switch.
