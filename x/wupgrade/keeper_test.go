package wupgrade

import (
	"context"
	"testing"
	"time"

	"cosmossdk.io/core/header"
	storetypes "cosmossdk.io/store/types"
	"cosmossdk.io/x/upgrade"
	upgradekeeper "cosmossdk.io/x/upgrade/keeper"
	upgradetypes "cosmossdk.io/x/upgrade/types"
	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/runtime"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"
	"github.com/stretchr/testify/require"

	"github.com/openmetaearth/me-hub/x/wupgrade/types"
)

const authority = "gov"

func newScheduler(t *testing.T) (sdk.Context, Keeper, func() *upgradekeeper.Keeper) {
	t.Helper()
	keys := storetypes.NewKVStoreKeys(types.ModuleName, upgradetypes.StoreKey)
	ctx := testutil.DefaultContextWithKeys(keys, nil, nil)
	cdc := codec.NewProtoCodec(codectypes.NewInterfaceRegistry())
	home := t.TempDir()
	native := func() *upgradekeeper.Keeper {
		return upgradekeeper.NewKeeper(nil, runtime.NewKVStoreService(keys[upgradetypes.StoreKey]), cdc, home, nil, authority)
	}
	return ctx, NewKeeper(runtime.NewKVStoreService(keys[types.ModuleName]), cdc, native(), authority), native
}

func block(ctx sdk.Context, height int64, at time.Time) sdk.Context {
	return ctx.WithBlockHeight(height).WithBlockTime(at).WithHeaderInfo(header.Info{Height: height, Time: at})
}

func proposal(t time.Time) *types.MsgScheduleTimeUpgrade {
	return &types.MsgScheduleTimeUpgrade{Authority: authority, Plan: types.TimeUpgradePlan{Name: "next", TargetTime: t, Info: "release info"}}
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
			msg := proposal(target)
			_, err := k.ScheduleTimeUpgrade(before, msg)
			require.NoError(t, err)
			require.NoError(t, k.EndBlock(before))
			_, err = k.upgrades.GetUpgradePlan(before)
			require.ErrorIs(t, err, upgradetypes.ErrNoUpgradePlanFound)

			h := block(ctx, 41, target.Add(tc.lag))
			// A preinstalled target binary must not process H. Check against the same state.
			early := k
			early.upgrades = restart()
			early.upgrades.SetUpgradeHandler(msg.Plan.Name, func(_ context.Context, _ upgradetypes.Plan, vm module.VersionMap) (module.VersionMap, error) {
				return vm, nil
			})
			_, err = NewAppModule(early).PreBlock(h)
			require.ErrorContains(t, err, "binary updated before")
			_, err = NewAppModule(k).PreBlock(h)
			require.NoError(t, err)
			_, err = upgrade.PreBlocker(h, k.upgrades)
			require.NoError(t, err) // H still runs the old binary
			cached, commit := h.CacheContext()
			require.NoError(t, k.EndBlock(cached))
			p, err := k.pending(h)
			require.NoError(t, err)
			require.NotNil(t, p) // no changes escape a discarded block
			_, err = k.upgrades.GetUpgradePlan(h)
			require.ErrorIs(t, err, upgradetypes.ErrNoUpgradePlanFound)
			commit()
			require.NoError(t, k.EndBlock(h)) // resolving twice does not advance the height
			q, err := k.PendingTimeUpgrade(h, &types.QueryPendingTimeUpgradeRequest{})
			require.NoError(t, err)
			require.Nil(t, q.Plan)

			next := block(ctx, 42, h.BlockTime().Add(time.Second))
			want := upgradetypes.Plan{Name: msg.Plan.Name, Info: msg.Plan.Info, Height: 42}
			_, err = upgrade.PreBlocker(next, k.upgrades)
			require.ErrorContains(t, err, "UPGRADE") // no matching handler in old binary
			fresh := restart()
			onDisk, err := fresh.ReadUpgradeInfoFromDisk()
			require.NoError(t, err)
			require.Equal(t, want, onDisk)
			calls := 0
			fresh.SetUpgradeHandler(want.Name, func(_ context.Context, got upgradetypes.Plan, vm module.VersionMap) (module.VersionMap, error) {
				require.Equal(t, want, got)
				calls++
				return vm, nil
			})
			_, err = upgrade.PreBlocker(next, fresh)
			require.NoError(t, err)
			_, err = upgrade.PreBlocker(block(next, 43, next.BlockTime().Add(time.Second)), fresh)
			require.NoError(t, err)
			require.Equal(t, 1, calls)
			done, err := fresh.GetDoneHeight(next, want.Name)
			require.NoError(t, err)
			require.EqualValues(t, 42, done)
			_, err = k.ScheduleTimeUpgrade(next, proposal(next.BlockTime().Add(time.Hour)))
			require.ErrorContains(t, err, "already executed")
		})
	}
}

func TestAuthorityCancellationAndConflicts(t *testing.T) {
	ctx, k, _ := newScheduler(t)
	target := time.Unix(2000000000, 0).UTC()
	ctx = block(ctx, 50, target.Add(-time.Second))
	msg := proposal(target)
	msg.Authority = "user"
	_, err := k.ScheduleTimeUpgrade(ctx, msg)
	require.ErrorIs(t, err, upgradetypes.ErrInvalidSigner)
	msg.Authority = authority
	_, err = k.ScheduleTimeUpgrade(block(ctx, 51, target), msg)
	require.ErrorContains(t, err, "future")
	_, err = k.ScheduleTimeUpgrade(ctx, msg)
	require.NoError(t, err)
	_, err = k.ScheduleTimeUpgrade(ctx, msg)
	require.ErrorContains(t, err, "already pending")
	cancel := &types.MsgCancelTimeUpgrade{Authority: "user", Name: msg.Plan.Name}
	_, err = k.CancelTimeUpgrade(ctx, cancel)
	require.ErrorIs(t, err, upgradetypes.ErrInvalidSigner)
	cancel.Authority, cancel.Name = authority, "other"
	_, err = k.CancelTimeUpgrade(ctx, cancel)
	require.ErrorContains(t, err, "no pending")
	cancel.Name = msg.Plan.Name
	_, err = k.CancelTimeUpgrade(ctx, cancel)
	require.NoError(t, err)
	require.NoError(t, k.EndBlock(block(ctx, 51, target)))
	_, err = k.upgrades.GetUpgradePlan(ctx)
	require.ErrorIs(t, err, upgradetypes.ErrNoUpgradePlanFound)

	_, err = k.ScheduleTimeUpgrade(ctx, msg)
	require.NoError(t, err)
	heightPlan := upgradetypes.Plan{Name: "height-upgrade", Height: 100}
	require.NoError(t, k.upgrades.ScheduleUpgrade(ctx, heightPlan))
	require.NoError(t, k.EndBlock(block(ctx, 51, target)))
	got, err := k.upgrades.GetUpgradePlan(ctx)
	require.NoError(t, err)
	require.Equal(t, heightPlan, got)
	p, err := k.pending(ctx)
	require.NoError(t, err)
	require.Nil(t, p)
	_, err = k.ScheduleTimeUpgrade(ctx, msg)
	require.ErrorContains(t, err, "already scheduled")
}
