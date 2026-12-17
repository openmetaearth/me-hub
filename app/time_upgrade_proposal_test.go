package app_test

import (
	"testing"
	"time"

	"cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	govkeeper "github.com/cosmos/cosmos-sdk/x/gov/keeper"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	"github.com/stretchr/testify/require"

	"github.com/openmetaearth/me-hub/app/apptesting"
	"github.com/openmetaearth/me-hub/testutil/sample"
	wupgradetypes "github.com/openmetaearth/me-hub/x/wupgrade/types"
)

func TestTimeUpgradeProposalVotingEnd(t *testing.T) {
	app := apptesting.Setup(t)
	start := time.Date(2026, 12, 17, 1, 10, 5, 522553225, time.UTC)
	ctx := app.NewContext(false).WithBlockTime(start)
	gov := app.GovKeeper
	server := govkeeper.NewMsgServerImpl(&gov.Keeper)
	params, err := gov.Params.Get(ctx)
	require.NoError(t, err)
	regular, expedited := 30*time.Minute, 5*time.Minute
	params.VotingPeriod, params.ExpeditedVotingPeriod = &regular, &expedited
	require.NoError(t, gov.Params.Set(ctx, params))
	proposer := sample.Acc()
	apptesting.FundAccount(app, ctx, proposer, params.ExpeditedMinDeposit)
	schedule := func(target time.Time) sdk.Msg {
		return &wupgradetypes.MsgScheduleTimeUpgrade{
			Authority: gov.GetAuthority(),
			Plan:      wupgradetypes.TimeUpgradePlan{Name: "next", TargetTime: target},
		}
	}

	for _, tc := range []struct {
		name      string
		target    time.Time
		expedited bool
		invalid   bool
	}{
		{"target passed during voting", time.Date(2026, 12, 17, 1, 40, 0, 0, time.UTC), false, true},
		{"equal", start.Add(regular), false, true},
		{"one nanosecond later", start.Add(regular + time.Nanosecond), false, false},
		{"expedited equal", start.Add(expedited), true, true},
		{"expedited before regular end", start.Add(expedited + time.Second), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx, _ := ctx.CacheContext()
			deposit := params.MinDeposit
			if tc.expedited {
				deposit = params.ExpeditedMinDeposit
			}
			msg, err := govv1.NewMsgSubmitProposal([]sdk.Msg{schedule(tc.target)}, deposit, proposer.String(), "", "upgrade", "schedule", tc.expedited)
			require.NoError(t, err)
			res, err := server.SubmitProposal(tx, msg)
			if tc.invalid {
				require.ErrorIs(t, err, govtypes.ErrInvalidProposalMsg)
				require.ErrorContains(t, err, "voting_end_time")
				require.Nil(t, res)
				return
			}
			require.NoError(t, err)
			p, err := gov.Proposals.Get(tx, res.ProposalId)
			require.NoError(t, err)
			require.Equal(t, govv1.StatusVotingPeriod, p.Status)
			require.True(t, tc.target.After(*p.VotingEndTime))
		})
	}

	t.Run("submission before any deposit", func(t *testing.T) {
		tx, _ := ctx.CacheContext()
		msgs := []sdk.Msg{schedule(start.Add(regular - time.Second))}
		_, err := gov.SubmitProposal(tx, msgs, "", "upgrade", "schedule", proposer, false)
		require.ErrorIs(t, err, govtypes.ErrInvalidProposalMsg)
	})

	t.Run("additional deposit during voting uses the existing deadline", func(t *testing.T) {
		tx, _ := ctx.CacheContext()
		msgs := []sdk.Msg{schedule(start.Add(regular + time.Second))}
		msg, err := govv1.NewMsgSubmitProposal(msgs, params.MinDeposit, proposer.String(), "", "upgrade", "schedule", false)
		require.NoError(t, err)
		res, err := server.SubmitProposal(tx, msg)
		require.NoError(t, err)
		_, err = server.Deposit(tx.WithBlockTime(start.Add(time.Minute)), govv1.NewMsgDeposit(proposer, res.ProposalId, params.MinDeposit))
		require.NoError(t, err)
	})

	t.Run("delayed deposit moves voting end past rescheduled upgrade", func(t *testing.T) {
		initial := sdk.Coins(params.MinDeposit).QuoInt(math.NewInt(2))
		cancel := &wupgradetypes.MsgCancelTimeUpgrade{Authority: gov.GetAuthority(), Name: "old"}
		msgs := []sdk.Msg{cancel, schedule(start.Add(regular + time.Second))}
		msg, err := govv1.NewMsgSubmitProposal(msgs, initial, proposer.String(), "", "upgrade", "reschedule", false)
		require.NoError(t, err)
		res, err := server.SubmitProposal(ctx, msg)
		require.NoError(t, err)
		tx, _ := ctx.WithBlockTime(start.Add(2 * time.Second)).CacheContext()
		_, err = server.Deposit(tx, govv1.NewMsgDeposit(proposer, res.ProposalId, sdk.Coins(params.MinDeposit).Sub(initial...)))
		require.ErrorIs(t, err, govtypes.ErrInvalidProposalMsg)
		require.ErrorContains(t, err, start.Add(regular+2*time.Second).Format(time.RFC3339Nano))
	})
}
