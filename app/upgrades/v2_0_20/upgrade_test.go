package v2020_test

import (
	"testing"
	"time"

	dbm "github.com/cometbft/cometbft-db"
	abci "github.com/cometbft/cometbft/abci/types"
	"github.com/cometbft/cometbft/libs/log"
	tmproto "github.com/cometbft/cometbft/proto/tendermint/types"
	"github.com/cosmos/cosmos-sdk/store"
	storetypes "github.com/cosmos/cosmos-sdk/store/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
	upgradekeeper "github.com/cosmos/cosmos-sdk/x/upgrade/keeper"
	upgradetypes "github.com/cosmos/cosmos-sdk/x/upgrade/types"
	"github.com/stretchr/testify/require"

	"github.com/openmetaearth/me-hub/app"
	"github.com/openmetaearth/me-hub/app/apptesting"
	"github.com/openmetaearth/me-hub/app/keepers"
	v2020 "github.com/openmetaearth/me-hub/app/upgrades/v2_0_20"
	wupgradetypes "github.com/openmetaearth/me-hub/x/wupgrade/types"
)

func TestV2020AddsTimeUpgradeStore(t *testing.T) {
	// Simulate the last committed state of a binary without wupgrade.
	genesis := apptesting.Setup(t, false)
	versions := genesis.UpgradeKeeper.GetModuleVersionMap(genesis.NewContext(false, tmproto.Header{}))
	delete(versions, wupgradetypes.ModuleName)
	db := dbm.NewMemDB()
	logger := log.NewNopLogger()
	legacy := store.NewCommitMultiStore(db)
	for name, key := range keepers.KVStoreKeys {
		if name != wupgradetypes.ModuleName {
			legacy.MountStoreWithDB(key, storetypes.StoreTypeIAVL, nil)
		}
	}
	require.NoError(t, legacy.LoadLatestVersion())
	oldCtx := sdk.NewContext(legacy, tmproto.Header{Height: 1}, false, logger)
	gov := authtypes.NewModuleAddress(govtypes.ModuleName).String()
	home := t.TempDir()
	enc := app.MakeEncodingConfig()
	oldUpgrade := upgradekeeper.NewKeeper(nil, keepers.KVStoreKeys[upgradetypes.StoreKey], enc.Codec, home, nil, gov)
	oldUpgrade.SetModuleVersionMap(oldCtx, versions)
	plan := upgradetypes.Plan{Name: v2020.UpgradeName, Height: 2}
	require.NoError(t, oldUpgrade.ScheduleUpgrade(oldCtx, plan))
	require.EqualValues(t, 1, legacy.Commit().Version)
	require.NoError(t, oldUpgrade.DumpUpgradeInfoToDisk(plan.Height, plan))

	a := app.New(logger, db, nil, true, nil, home, 0, enc, apptesting.EmptyAppOptions{})
	ctx := a.NewUncachedContext(false, tmproto.Header{Height: plan.Height})
	require.Equal(t, versions, a.UpgradeKeeper.GetModuleVersionMap(ctx))
	stored, found := a.UpgradeKeeper.GetUpgradePlan(ctx)
	require.True(t, found)
	require.Equal(t, plan, stored)
	a.UpgradeKeeper.ApplyUpgrade(ctx, stored)
	versions[wupgradetypes.ModuleName] = 1
	require.Equal(t, versions, a.UpgradeKeeper.GetModuleVersionMap(ctx))
	require.Equal(t, plan.Height, a.UpgradeKeeper.GetDoneHeight(ctx, plan.Name))
	pending, err := a.TimeUpgradeKeeper.PendingTimeUpgrade(ctx, &wupgradetypes.QueryPendingTimeUpgradeRequest{})
	require.NoError(t, err)
	require.Nil(t, pending.Plan)
	require.Equal(t, plan.Height, a.CommitMultiStore().Commit().Version)

	// The old upgrade-info file is left on disk; restarting must keep the new store.
	restarted := app.New(logger, db, nil, true, nil, home, 0, enc, apptesting.EmptyAppOptions{})
	ctx = restarted.NewUncachedContext(false, tmproto.Header{Height: plan.Height})
	require.Equal(t, versions, restarted.UpgradeKeeper.GetModuleVersionMap(ctx))
	pending, err = restarted.TimeUpgradeKeeper.PendingTimeUpgrade(ctx, &wupgradetypes.QueryPendingTimeUpgradeRequest{})
	require.NoError(t, err)
	require.Nil(t, pending.Plan)
}

func TestGovernanceSchedulesTimeUpgrade(t *testing.T) {
	a := apptesting.Setup(t, false)
	now := time.Unix(2_000_000_000, 0).UTC()
	ctx := a.NewContext(false, tmproto.Header{Height: 10, Time: now})
	require.EqualValues(t, 1, a.UpgradeKeeper.GetModuleVersionMap(ctx)[wupgradetypes.ModuleName])
	proposer := sdk.AccAddress([]byte("time-upgrade-voter"))
	votingPeriod := *a.GovKeeper.GetParams(ctx).VotingPeriod
	msg := &wupgradetypes.MsgScheduleTimeUpgrade{
		Authority: a.GovKeeper.GetGovernanceAccount(ctx).GetAddress().String(),
		Plan: wupgradetypes.TimeUpgradePlan{
			Name:       "vNEXT",
			TargetTime: now.Add(votingPeriod).Add(time.Second),
			Info:       "release info",
		},
	}
	proposal, err := a.GovKeeper.SubmitProposal(ctx, []sdk.Msg{msg}, "", "Time upgrade", "Schedule the next upgrade", proposer)
	require.NoError(t, err)
	a.GovKeeper.ActivateVotingPeriod(ctx, proposal)
	a.StakingKeeper.IterateBondedValidatorsByPower(ctx, func(_ int64, val stakingtypes.ValidatorI) bool {
		require.NoError(t, a.GovKeeper.AddVote(ctx, proposal.Id, sdk.AccAddress(val.GetOperator()), govv1.NewNonSplitVoteOption(govv1.OptionYes), ""))
		return false
	})

	// EndBlock executes the governance proposal but must not resolve a future target yet.
	ctx = ctx.WithBlockTime(now.Add(votingPeriod))
	a.EndBlocker(ctx, abci.RequestEndBlock{Height: ctx.BlockHeight()})
	passed, found := a.GovKeeper.GetProposal(ctx, proposal.Id)
	require.True(t, found)
	require.Equal(t, govv1.StatusPassed, passed.Status)
	query := a.GRPCQueryRouter().Route("/metaearth.wupgrade.Query/PendingTimeUpgrade")
	require.NotNil(t, query)
	result, err := query(ctx, abci.RequestQuery{})
	require.NoError(t, err)
	var pending wupgradetypes.QueryPendingTimeUpgradeResponse
	require.NoError(t, a.AppCodec().Unmarshal(result.Value, &pending))
	require.Equal(t, &msg.Plan, pending.Plan)
	_, found = a.UpgradeKeeper.GetUpgradePlan(ctx)
	require.False(t, found)

	ctx = ctx.WithBlockHeight(11).WithBlockTime(msg.Plan.TargetTime)
	a.EndBlocker(ctx, abci.RequestEndBlock{Height: ctx.BlockHeight()})
	resolved, found := a.UpgradeKeeper.GetUpgradePlan(ctx)
	require.True(t, found)
	require.Equal(t, upgradetypes.Plan{Name: msg.Plan.Name, Height: 12, Info: msg.Plan.Info}, resolved)
}
