package regiongov_test

import (
	"testing"
	"time"

	"cosmossdk.io/log"
	"cosmossdk.io/store"
	"cosmossdk.io/store/metrics"
	storetypes "cosmossdk.io/store/types"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	dbm "github.com/cosmos/cosmos-db"
	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	_ "github.com/openmetaearth/me-hub/app/params"
	"github.com/openmetaearth/me-hub/testutil/sample"
	"github.com/openmetaearth/me-hub/x/regiongov"
	"github.com/openmetaearth/me-hub/x/regiongov/keeper"
	"github.com/openmetaearth/me-hub/x/regiongov/types"
)

func TestInitExportGenesis(t *testing.T) {
	proposer := sample.AccAddress()
	receiver := sample.AccAddress()
	operatorAcc := sample.AccAddress()
	operator := sdk.ValAddress(sdk.MustAccAddressFromBech32(operatorAcc)).String()
	equity := sample.AccAddress()
	now := time.Unix(1_700_000_000, 0).UTC()

	genesis := types.GenesisState{
		Params:           types.DefaultParams(),
		ProposalSeq:      1,
		PendingActionSeq: 1,
		Proposals: []types.Proposal{{
			Id:            1,
			Kind:          types.ProposalKindTreasuryWithdraw,
			Proposer:      proposer,
			Title:         "global treasury",
			Summary:       "public",
			Status:        types.ProposalStatusVoting,
			SubmitTime:    now,
			VotingEndTime: now.Add(2 * time.Hour),
			VotingPeriod:  7200,
			Electorate:    types.ElectorateKindCountryRegionOperators,
			Treasury: &types.TreasuryWithdrawPayload{Withdrawals: []types.Withdrawal{{
				RegionId: "me_earth",
				Receiver: receiver,
				Amount:   sdk.NewCoins(sdk.NewInt64Coin("umec", 100)),
			}}},
		}},
		Electors: []types.Elector{{ProposalId: 1, Operator: operatorAcc, RegionId: "cn"}},
		Votes:    []types.Vote{{ProposalId: 1, Voter: operatorAcc, Option: types.VoteOptionYes}},
		Equities: []types.RegionEquity{{RegionId: "cn", Addresses: []string{equity}}},
		TreasuryReceivers: []types.RegionTreasuryReceivers{{RegionId: "cn", Addresses: []string{receiver, equity}}},
		RegionFreezes: []types.RegionFreeze{{
			RegionId: "us",
			Frozen:   true,
		}},
		EquityFreezes: []types.EquityFreeze{{
			RegionId: "cn",
			Address:  equity,
			Frozen:   true,
		}},
		PendingActions: []types.PendingAction{{
			Id:         1,
			Kind:       types.PendingActionKindSetEquity,
			Status:     types.PendingActionStatusPending,
			RegionId:   "cn",
			Proposer:   operatorAcc,
			Addresses:  []string{equity},
			SubmitTime: now,
		}},
	}
	require.NoError(t, genesis.Validate())

	k, ctx := newKeeper(t)
	regiongov.InitGenesis(ctx, k, genesis)
	exported := regiongov.ExportGenesis(ctx, k)

	require.Equal(t, genesis.Params, exported.Params)
	require.Equal(t, genesis.ProposalSeq, exported.ProposalSeq)
	require.Equal(t, genesis.PendingActionSeq, exported.PendingActionSeq)
	require.Equal(t, genesis.Proposals, exported.Proposals)
	require.Equal(t, genesis.Electors, exported.Electors)
	require.Equal(t, genesis.Votes, exported.Votes)
	require.Equal(t, genesis.Equities, exported.Equities)
	require.Equal(t, genesis.TreasuryReceivers, exported.TreasuryReceivers)
	require.Equal(t, genesis.RegionFreezes, exported.RegionFreezes)
	require.Equal(t, genesis.EquityFreezes, exported.EquityFreezes)
	require.Equal(t, genesis.PendingActions, exported.PendingActions)
	require.NoError(t, exported.Validate())

	// Old exports used validator addresses for counted country operators. Import
	// them into the same account key and export the normalized signer address.
	genesis.Electors[0].Operator = operator
	require.NoError(t, genesis.Validate())
	legacyKeeper, legacyCtx := newKeeper(t)
	regiongov.InitGenesis(legacyCtx, legacyKeeper, genesis)
	require.Equal(t, exported, regiongov.ExportGenesis(legacyCtx, legacyKeeper))
	elector, found := legacyKeeper.GetElector(legacyCtx, 1, operatorAcc)
	require.True(t, found)
	require.Equal(t, operatorAcc, elector.Operator)
}

func TestGenesisExportsOnlyConfiguredTreasuryReceivers(t *testing.T) {
	genesis := types.DefaultGenesis()
	single := types.RegionTreasuryReceivers{RegionId: "chn", Addresses: []string{sample.AccAddress()}}
	genesis.TreasuryReceivers = []types.RegionTreasuryReceivers{single, {RegionId: "usa"}}
	require.NoError(t, genesis.Validate())

	k, ctx := newKeeper(t)
	regiongov.InitGenesis(ctx, k, *genesis)
	require.Equal(t, []types.RegionTreasuryReceivers{single}, regiongov.ExportGenesis(ctx, k).TreasuryReceivers)
}

func TestGenesisRejectsDuplicateTreasuryReceiverRegions(t *testing.T) {
	genesis := types.DefaultGenesis()
	addresses := []string{sample.AccAddress(), sample.AccAddress()}
	genesis.TreasuryReceivers = []types.RegionTreasuryReceivers{
		{RegionId: "USA", Addresses: addresses}, {RegionId: "usa", Addresses: addresses},
	}
	require.ErrorContains(t, genesis.Validate(), "duplicate treasury receivers for region usa")
}

func TestQueryParams(t *testing.T) {
	k, ctx := newKeeper(t)
	regiongov.InitGenesis(ctx, k, *types.DefaultGenesis())

	res, err := k.Params(sdk.WrapSDKContext(ctx), &types.QueryParamsRequest{})
	require.NoError(t, err)
	require.Equal(t, uint64(3600), res.Params.MinVotingPeriod)
	require.Equal(t, uint32(51), res.Params.PassThresholdPercent)
	require.Equal(t, uint32(1), res.Params.EquityWithdrawPercent)
}

func TestInitGenesisPreservesConfiguredMinVotingPeriod(t *testing.T) {
	genesis := types.DefaultGenesis()
	genesis.Params.MinVotingPeriod = 120
	k, ctx := newKeeper(t)
	regiongov.InitGenesis(ctx, k, *genesis)

	require.Equal(t, uint64(120), k.GetParams(ctx).MinVotingPeriod)
	require.Equal(t, genesis.Params, regiongov.ExportGenesis(ctx, k).Params)
}

// Genesis import/export and parameter queries do not call other modules.
func newKeeper(t *testing.T) (keeper.Keeper, sdk.Context) {
	t.Helper()
	storeKey := storetypes.NewKVStoreKey(types.StoreKey)
	db := dbm.NewMemDB()
	stateStore := store.NewCommitMultiStore(db, log.NewNopLogger(), metrics.NewNoOpMetrics())
	stateStore.MountStoreWithDB(storeKey, storetypes.StoreTypeIAVL, db)
	require.NoError(t, stateStore.LoadLatestVersion())

	cdc := codec.NewProtoCodec(codectypes.NewInterfaceRegistry())
	k := keeper.NewKeeper(cdc, storeKey, nil, nil)
	ctx := sdk.NewContext(stateStore, cmtproto.Header{}, false, log.NewNopLogger())
	return k, ctx
}
