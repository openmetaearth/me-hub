package v3rc2_test

import (
	"testing"

	"cosmossdk.io/core/header"
	"cosmossdk.io/log"
	"cosmossdk.io/store"
	"cosmossdk.io/store/metrics"
	storetypes "cosmossdk.io/store/types"
	upgradetypes "cosmossdk.io/x/upgrade/types"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	dbm "github.com/cosmos/cosmos-db"
	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/client/flags"
	"github.com/cosmos/cosmos-sdk/testutil/sims"
	"github.com/stretchr/testify/require"

	"github.com/openmetaearth/me-hub/app"
	"github.com/openmetaearth/me-hub/app/apptesting"
	wupgradetypes "github.com/openmetaearth/me-hub/x/wupgrade/types"
)

func TestV3RC2Upgrade(t *testing.T) {
	for _, tc := range []struct {
		planName  string
		state     string
		withStore bool
	}{
		{"v3.0.0.rc2", "RC1", false},
		{"v3.0.0.rc2", "scheduler already enabled", true},
		{"enable-time-upgrades", "RC1", false},
		{"enable-time-upgrades", "scheduler already enabled", true},
	} {
		t.Run(tc.planName+"/"+tc.state, func(t *testing.T) {
			name := tc.planName
			const height int64 = 3
			db, home, logger := dbm.NewMemDB(), t.TempDir(), log.NewNopLogger()
			key := app.KVStoreKeys[wupgradetypes.ModuleName]
			old := store.NewCommitMultiStore(db, logger, metrics.NewNoOpMetrics())
			for _, k := range app.KVStoreKeys {
				if tc.withStore || k != key {
					old.MountStoreWithDB(k, storetypes.StoreTypeIAVL, nil)
				}
			}
			require.NoError(t, old.LoadLatestVersion())
			if tc.withStore {
				old.GetKVStore(key).Set([]byte("existing"), []byte("keep"))
			}
			enc := app.MakeEncodingConfig()
			open := func() *app.App {
				return app.New(logger, db, nil, false, nil, home, 0, enc,
					sims.AppOptionsMap{flags.FlagHome: home, "skip-wasm-init": true}, baseapp.SetChainID(apptesting.TestChainID))
			}
			// Seed the committed pre-upgrade layout and the same plan and disk marker
			// the old binary leaves at the handoff. Don't mount the missing store on RC1.
			before := open()
			vm := before.ModuleManager().GetVersionMap()
			if !tc.withStore {
				delete(vm, wupgradetypes.ModuleName)
			}
			ctx := before.NewUncachedContext(false, cmtproto.Header{}).WithMultiStore(old)
			require.NoError(t, before.UpgradeKeeper.SetModuleVersionMap(ctx, vm))
			plan := upgradetypes.Plan{Name: name, Height: height}
			require.NoError(t, before.UpgradeKeeper.ScheduleUpgrade(ctx, plan))
			old.Commit()
			require.Equal(t, height-1, old.Commit().Version)
			require.NoError(t, before.UpgradeKeeper.DumpUpgradeInfoToDisk(height, plan))

			rc2 := open()
			require.True(t, rc2.UpgradeKeeper.HasHandler(name))
			require.True(t, rc2.UpgradeKeeper.HasHandler("enable-time-upgrades"))
			require.NoError(t, rc2.LoadLatestVersion())
			ctx = rc2.NewUncachedContext(false, cmtproto.Header{Height: height}).WithHeaderInfo(header.Info{Height: height})
			_, err := rc2.PreBlocker(ctx, nil)
			require.NoError(t, err)
			got, err := rc2.UpgradeKeeper.GetModuleVersionMap(ctx)
			require.NoError(t, err)
			require.Equal(t, rc2.ModuleManager().GetVersionMap(), got)
			done, err := rc2.UpgradeKeeper.GetDoneHeight(ctx, name)
			require.NoError(t, err)
			require.Equal(t, height, done)
			require.Equal(t, height, rc2.CommitMultiStore().Commit().Version)

			// A stale upgrade-info.json must not try to add the store again on restart.
			restarted := open()
			require.NoError(t, restarted.LoadLatestVersion())
			data := restarted.CommitMultiStore().GetKVStore(key)
			if tc.withStore {
				require.Equal(t, []byte("keep"), data.Get([]byte("existing")))
			} else {
				require.Nil(t, data.Get([]byte("existing")))
			}
		})
	}
}
