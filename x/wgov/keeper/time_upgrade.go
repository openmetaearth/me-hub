package keeper

import (
	"context"
	"time"

	sdk "github.com/cosmos/cosmos-sdk/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"

	wupgradetypes "github.com/openmetaearth/me-hub/x/wupgrade/types"
)

type timeUpgradeHooks struct {
	// The empty hook list handles the other governance events as no-ops.
	govtypes.MultiGovHooks
	gov *Keeper
}

// TimeUpgradeHooks rejects schedules that cannot execute even if the vote passes.
func (k *Keeper) TimeUpgradeHooks() govtypes.GovHooks {
	return timeUpgradeHooks{gov: k}
}

func (h timeUpgradeHooks) AfterProposalSubmission(ctx context.Context, id uint64) error {
	return h.checkUpgradeTargets(ctx, id)
}

// A later deposit can start voting in a different block, with a different end time.
func (h timeUpgradeHooks) AfterProposalDeposit(ctx context.Context, id uint64, _ sdk.AccAddress) error {
	return h.checkUpgradeTargets(ctx, id)
}

func (h timeUpgradeHooks) checkUpgradeTargets(ctx context.Context, id uint64) error {
	proposal, err := h.gov.Proposals.Get(ctx, id)
	if err != nil {
		return err
	}
	msgs, err := proposal.GetMsgs()
	if err != nil {
		return err
	}
	end := proposal.VotingEndTime
	for _, msg := range msgs {
		schedule, ok := msg.(*wupgradetypes.MsgScheduleTimeUpgrade)
		if !ok {
			continue
		}
		if end == nil {
			// Before the minimum deposit is met, voting can start no earlier than this block.
			params, err := h.gov.Params.Get(ctx)
			if err != nil {
				return err
			}
			period := params.VotingPeriod
			if proposal.Expedited {
				period = params.ExpeditedVotingPeriod
			}
			earliest := sdk.UnwrapSDKContext(ctx).BlockTime().Add(*period)
			end = &earliest
		}
		if target := schedule.Plan.TargetTime; !target.After(*end) {
			return govtypes.ErrInvalidProposalMsg.Wrapf("target_time %s must be after voting_end_time %s",
				target.UTC().Format(time.RFC3339Nano), end.UTC().Format(time.RFC3339Nano))
		}
	}
	return nil
}
