<!--
Guiding Principles:

Changelogs are for humans, not machines.
There should be an entry for every single version.
The same types of changes should be grouped.
Versions and sections should be linkable.
The latest version comes first.
The release date of each version is displayed.
Mention whether you follow Semantic Versioning.

Usage:

Change log entries are to be added to the Unreleased section under the
appropriate stanza (see below). Each entry should ideally include a tag and
the Github issue reference in the following format:

* (<tag>) \#<issue-number> message

The issue numbers will later be link-ified during the release process so you do
not have to worry about including a link manually, but you can if you wish.

Types of changes (Stanzas):

"Features" for new features.
"Improvements" for changes in existing functionality.
"Deprecated" for soon-to-be removed features.
"Bug Fixes" for any bug fixes.
"Client Breaking" for breaking CLI commands and REST routes used by end-users.
"API Breaking" for breaking exported APIs used by developers building on SDK.
"State Machine Breaking" for any changes that result in a different AppState
given same genesisState and txList.
Ref: https://keepachangelog.com/en/1.0.0/
-->

# Changelog

## Unreleased

### State Machine Breaking

* (gov, wupgrade) Reject time-based upgrade proposals whose `target_time` is at or before the earliest voting deadline. Recheck the deadline when deposits start voting.
* (upgrade) **v3.0.0.rc4** — Upgrade from RC3 (`f45d0f13`) using the exact plan name `v3.0.0.rc4`. Keep RC3 running until the upgrade height. The handler sets the following six global parameters even if they were customized or inherited from v2:

  | Module | Parameter | RC3 default | RC4 value |
  | --- | --- | ---: | ---: |
  | rollapp | `app_registration_fee` | 10¹⁸ umec | 100,000,000 umec (1 MEC) |
  | rollapp | `min_sequencer_bond_global` | 10²⁰ umec | 100,000,000 umec (1 MEC) |
  | rollapp | `liveness_slash_blocks` | 7,200 Hub blocks | 6,000 Hub blocks |
  | rollapp | `liveness_slash_interval` | 600 Hub blocks | 500 Hub blocks |
  | sequencer | `notice_period` | 7 days | 24 hours |
  | sequencer | `liveness_slash_min_absolute` | 10¹⁸ umec | 100,000,000 umec (1 MEC) |

  The global bond floor applies when creating a Rollapp or updating its minimum bond. Existing per-Rollapp minimums, bonded tokens and account balances are unchanged. The new scheduling parameters apply to future scheduling decisions; existing liveness events and notice deadlines are not moved. No stores are added or removed.

### Features

* (node) Inspect [application state retention](README.md#checking-application-state-retention) with `med q node pruning` and `med q node state-available HEIGHT`, REST, gRPC or ABCI. Prometheus metrics expose per-node retention estimates, pruning settings and check health. Monitoring does not change consensus or pruning behavior.
* (tools) Add helpers for checking retention across nodes and preparing height- or time-based upgrade proposals.

### Bug Fixes

* (rollapp, sequencer) Use 10⁸ base units per MEC for module defaults. The Rollapp CLI accepts `--min-sequencer-bond` in integer `umec`, not whole MEC.
