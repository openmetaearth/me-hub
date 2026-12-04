package v3rc3_test

import (
	"testing"

	"cosmossdk.io/core/header"
	"cosmossdk.io/log"
	upgradetypes "cosmossdk.io/x/upgrade/types"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	dbm "github.com/cosmos/cosmos-db"
	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/client/flags"
	"github.com/cosmos/cosmos-sdk/testutil/sims"
	"github.com/stretchr/testify/require"

	"github.com/openmetaearth/me-hub/app"
	"github.com/openmetaearth/me-hub/app/apptesting"
)

func TestV3RC3Upgrade(t *testing.T) {
	db, home, enc := dbm.NewMemDB(), t.TempDir(), app.MakeEncodingConfig()
	open := func() *app.App {
		t.Helper()
		a := app.New(log.NewNopLogger(), db, nil, false, nil, home, 0, enc,
			sims.AppOptionsMap{flags.FlagHome: home, "skip-wasm-init": true}, baseapp.SetChainID(apptesting.TestChainID))
		require.NoError(t, a.LoadLatestVersion())
		return a
	}

	// Seed the committed state and disk marker left at the RC2 handoff.
	before := open()
	vm := before.ModuleManager().GetVersionMap()
	ctx := before.NewUncachedContext(false, cmtproto.Header{Height: 1}).WithHeaderInfo(header.Info{Height: 1})
	plan := upgradetypes.Plan{Name: "v3.0.0.rc3", Height: 2}
	require.NoError(t, before.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
	require.NoError(t, before.UpgradeKeeper.ScheduleUpgrade(ctx, plan))
	require.Equal(t, plan.Height-1, before.CommitMultiStore().Commit().Version)
	require.NoError(t, before.UpgradeKeeper.DumpUpgradeInfoToDisk(plan.Height, plan))

	rc3 := open()
	ctx = rc3.NewUncachedContext(false, cmtproto.Header{Height: plan.Height}).WithHeaderInfo(header.Info{Height: plan.Height})
	_, err := rc3.PreBlocker(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, plan.Height, rc3.CommitMultiStore().Commit().Version)

	restarted := open()
	next := plan.Height + 1
	ctx = restarted.NewUncachedContext(false, cmtproto.Header{Height: next}).WithHeaderInfo(header.Info{Height: next})
	_, err = restarted.PreBlocker(ctx, nil)
	require.NoError(t, err)
	done, err := restarted.UpgradeKeeper.GetDoneHeight(ctx, plan.Name)
	require.NoError(t, err)
	require.Equal(t, plan.Height, done)
	got, err := restarted.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, vm, got)
}
