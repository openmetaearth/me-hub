package wupgrade

import (
	"testing"
	"time"

	dbm "github.com/cometbft/cometbft-db"
	abci "github.com/cometbft/cometbft/abci/types"
	"github.com/cometbft/cometbft/libs/log"
	tmproto "github.com/cometbft/cometbft/proto/tendermint/types"
	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/store"
	storetypes "github.com/cosmos/cosmos-sdk/store/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	"github.com/cosmos/cosmos-sdk/x/upgrade"
	upgradekeeper "github.com/cosmos/cosmos-sdk/x/upgrade/keeper"
	upgradetypes "github.com/cosmos/cosmos-sdk/x/upgrade/types"
	"github.com/stretchr/testify/require"

	"github.com/openmetaearth/me-hub/x/wupgrade/types"
)

func newScheduler(t *testing.T) (sdk.Context, Keeper, func() *upgradekeeper.Keeper) {
	t.Helper()
	key := storetypes.NewKVStoreKey(types.ModuleName)
	upgradeKey := storetypes.NewKVStoreKey(upgradetypes.StoreKey)
	ms := store.NewCommitMultiStore(dbm.NewMemDB())
	ms.MountStoreWithDB(key, storetypes.StoreTypeIAVL, nil)
	ms.MountStoreWithDB(upgradeKey, storetypes.StoreTypeIAVL, nil)
	require.NoError(t, ms.LoadLatestVersion())
	ctx := sdk.NewContext(ms, tmproto.Header{}, false, log.NewNopLogger())
	cdc := codec.NewProtoCodec(codectypes.NewInterfaceRegistry())
	home := t.TempDir()
	authority := authtypes.NewModuleAddress(govtypes.ModuleName).String()
	native := func() *upgradekeeper.Keeper {
		return upgradekeeper.NewKeeper(nil, upgradeKey, cdc, home, nil, authority)
	}
	return ctx, NewKeeper(key, cdc, native(), authority), native
}

func block(ctx sdk.Context, height int64, at time.Time) sdk.Context {
	return ctx.WithBlockHeight(height).WithBlockTime(at)
}

func proposal(authority string, target time.Time) *types.MsgScheduleTimeUpgrade {
	return &types.MsgScheduleTimeUpgrade{Authority: authority, Plan: types.TimeUpgradePlan{Name: "next", TargetTime: target, Info: "release info"}}
}

func TestTimeUpgradeHandoff(t *testing.T) {
	for _, tc := range []struct {
		name string
		lag  time.Duration
	}{{"equality", 0}, {"first block after downtime", 48 * time.Hour}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, k, restart := newScheduler(t)
			target := time.Unix(2000000000, 100).UTC()
			before := block(ctx, 40, target.Add(-time.Nanosecond))
			msg := proposal(k.authority, target)
			_, err := k.ScheduleTimeUpgrade(before, msg)
			require.NoError(t, err)
			require.NoError(t, k.EndBlock(before))
			_, found := k.upgrades.GetUpgradePlan(before)
			require.False(t, found)

			h := block(ctx, 41, target.Add(tc.lag))
			// A preinstalled target binary must not process H. Check against the same state.
			early := k
			early.upgrades = restart()
			early.upgrades.SetUpgradeHandler(msg.Plan.Name, func(_ sdk.Context, _ upgradetypes.Plan, vm module.VersionMap) (module.VersionMap, error) {
				return vm, nil
			})
			begin := abci.RequestBeginBlock{}
			require.PanicsWithValue(t, `binary updated before time upgrade "next" resolved: run the previous binary`, func() {
				NewAppModule(early).BeginBlock(h, begin)
			})
			upgrade.BeginBlocker(k.upgrades, h, begin)
			NewAppModule(k).BeginBlock(h, begin) // H still runs the old binary
			cached, commit := h.CacheContext()
			require.NoError(t, k.EndBlock(cached))
			p, err := k.pending(h)
			require.NoError(t, err)
			require.NotNil(t, p) // no changes escape a discarded block
			_, found = k.upgrades.GetUpgradePlan(h)
			require.False(t, found)
			commit()
			require.NoError(t, k.EndBlock(h)) // resolving twice does not advance the height
			q, err := k.PendingTimeUpgrade(h, &types.QueryPendingTimeUpgradeRequest{})
			require.NoError(t, err)
			require.Nil(t, q.Plan)

			next := block(ctx, 42, h.BlockTime().Add(time.Second))
			want := upgradetypes.Plan{Name: msg.Plan.Name, Info: msg.Plan.Info, Height: 42}
			require.PanicsWithValue(t, upgrade.BuildUpgradeNeededMsg(want), func() {
				upgrade.BeginBlocker(k.upgrades, next, begin) // no matching handler in old binary
			})
			fresh := restart()
			onDisk, err := fresh.ReadUpgradeInfoFromDisk()
			require.NoError(t, err)
			require.Equal(t, want, onDisk)
			calls := 0
			fresh.SetUpgradeHandler(want.Name, func(_ sdk.Context, got upgradetypes.Plan, vm module.VersionMap) (module.VersionMap, error) {
				require.Equal(t, want, got)
				calls++
				return vm, nil
			})
			upgrade.BeginBlocker(fresh, next, begin)
			upgrade.BeginBlocker(fresh, block(next, 43, next.BlockTime().Add(time.Second)), begin)
			require.Equal(t, 1, calls)
			require.EqualValues(t, 42, fresh.GetDoneHeight(next, want.Name))
			_, err = k.ScheduleTimeUpgrade(next, proposal(k.authority, next.BlockTime().Add(time.Hour)))
			require.ErrorContains(t, err, "already executed")
		})
	}
}

func TestAuthorityCancellationAndConflicts(t *testing.T) {
	ctx, k, _ := newScheduler(t)
	target := time.Unix(2000000000, 0).UTC()
	ctx = block(ctx, 50, target.Add(-time.Second))
	msg := proposal("user", target)
	_, err := k.ScheduleTimeUpgrade(ctx, msg)
	require.ErrorIs(t, err, govtypes.ErrInvalidSigner)
	msg.Authority = k.authority
	_, err = k.ScheduleTimeUpgrade(block(ctx, 51, target), msg)
	require.ErrorContains(t, err, "future")
	_, err = k.ScheduleTimeUpgrade(ctx, msg)
	require.NoError(t, err)
	_, err = k.ScheduleTimeUpgrade(ctx, msg)
	require.ErrorContains(t, err, "already pending")
	cancel := &types.MsgCancelTimeUpgrade{Authority: "user", Name: msg.Plan.Name}
	_, err = k.CancelTimeUpgrade(ctx, cancel)
	require.ErrorIs(t, err, govtypes.ErrInvalidSigner)
	cancel.Authority, cancel.Name = k.authority, "other"
	_, err = k.CancelTimeUpgrade(ctx, cancel)
	require.ErrorContains(t, err, "no pending")
	cancel.Name = msg.Plan.Name
	_, err = k.CancelTimeUpgrade(ctx, cancel)
	require.NoError(t, err)
	require.NoError(t, k.EndBlock(block(ctx, 51, target)))
	_, found := k.upgrades.GetUpgradePlan(ctx)
	require.False(t, found)

	_, err = k.ScheduleTimeUpgrade(ctx, msg)
	require.NoError(t, err)
	heightPlan := upgradetypes.Plan{Name: "height-upgrade", Height: 100}
	require.NoError(t, k.upgrades.ScheduleUpgrade(ctx, heightPlan))
	require.NoError(t, k.EndBlock(ctx)) // even before the target time, the height plan wins
	got, found := k.upgrades.GetUpgradePlan(ctx)
	require.True(t, found)
	require.Equal(t, heightPlan, got)
	p, err := k.pending(ctx)
	require.NoError(t, err)
	require.Nil(t, p)
	_, err = k.ScheduleTimeUpgrade(ctx, msg)
	require.ErrorContains(t, err, "already scheduled")
}

func TestPendingTimeUpgradeGenesisRoundTrip(t *testing.T) {
	ctx, k, _ := newScheduler(t)
	am := NewAppModule(k)
	cdc := codec.NewProtoCodec(codectypes.NewInterfaceRegistry())
	plan := types.TimeUpgradePlan{Name: "next", TargetTime: time.Unix(2_000_000_000, 123).UTC(), Info: "release info"}
	genesis := cdc.MustMarshalJSON(&types.GenesisState{Pending: &plan})
	require.NoError(t, am.ValidateGenesis(cdc, nil, genesis))
	require.Empty(t, am.InitGenesis(ctx, cdc, genesis))

	var exported types.GenesisState
	require.NoError(t, cdc.UnmarshalJSON(am.ExportGenesis(ctx, cdc), &exported))
	require.Equal(t, &plan, exported.Pending)
}
