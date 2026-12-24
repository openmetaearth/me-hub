package v3rc7_test

import (
	"testing"
	"time"

	upgradetypes "cosmossdk.io/x/upgrade/types"
	abci "github.com/cometbft/cometbft/abci/types"
	"github.com/stretchr/testify/require"

	"github.com/openmetaearth/me-hub/app/apptesting"
)

func TestV3RC7Upgrade(t *testing.T) {
	a := apptesting.Setup(t)
	t.Cleanup(func() { require.NoError(t, a.Close()) })
	blockTime := time.Unix(1700000000, 0).UTC()
	_, err := a.FinalizeBlock(&abci.RequestFinalizeBlock{Height: 1, Time: blockTime})
	require.NoError(t, err)
	_, err = a.Commit()
	require.NoError(t, err)

	// Use the literal plan name that governance submits on chain.
	plan := upgradetypes.Plan{Name: "v3.0.0.rc7", Height: 2}
	require.True(t, a.UpgradeKeeper.HasHandler(plan.Name))
	ctx, err := a.CreateQueryContext(0, false)
	require.NoError(t, err)
	require.NoError(t, a.UpgradeKeeper.ScheduleUpgrade(a.NewUncachedContext(false, ctx.BlockHeader()), plan))

	_, err = a.FinalizeBlock(&abci.RequestFinalizeBlock{Height: plan.Height, Time: blockTime.Add(time.Second)})
	require.NoError(t, err)
	_, err = a.Commit()
	require.NoError(t, err)

	ctx, err = a.CreateQueryContext(0, false)
	require.NoError(t, err)
	done, err := a.UpgradeKeeper.GetDoneHeight(ctx, plan.Name)
	require.NoError(t, err)
	require.Equal(t, plan.Height, done)
	_, err = a.UpgradeKeeper.GetUpgradePlan(ctx)
	require.ErrorIs(t, err, upgradetypes.ErrNoUpgradePlanFound)
	vm, err := a.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, a.ModuleManager().GetVersionMap(), vm)
}
