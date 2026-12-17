package v3rc4_test

import (
	"testing"
	"time"

	"cosmossdk.io/core/header"
	"cosmossdk.io/log"
	"cosmossdk.io/math"
	upgradetypes "cosmossdk.io/x/upgrade/types"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	dbm "github.com/cosmos/cosmos-db"
	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/client/flags"
	"github.com/cosmos/cosmos-sdk/testutil/sims"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	"github.com/openmetaearth/me-hub/app"
	"github.com/openmetaearth/me-hub/app/apptesting"
	rollapptypes "github.com/openmetaearth/me-hub/x/rollapp/types"
	sequencertypes "github.com/openmetaearth/me-hub/x/sequencer/types"
)

func TestV3RC4Upgrade(t *testing.T) {
	for _, tc := range []struct {
		name   string
		bond   sdk.Coin
		notice time.Duration
	}{
		{"RC3 defaults", sdk.NewCoin("umec", math.NewIntWithDecimal(100, 18)), 7 * 24 * time.Hour},
		{"inherited v2 parameters", sdk.NewInt64Coin("umec", 50_000_000), time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, home := dbm.NewMemDB(), t.TempDir()
			open := func() *app.App {
				a := app.New(log.NewNopLogger(), db, nil, false, nil, home, 0, app.MakeEncodingConfig(),
					sims.AppOptionsMap{flags.FlagHome: home, "skip-wasm-init": true}, baseapp.SetChainID(apptesting.TestChainID))
				require.NoError(t, a.LoadLatestVersion())
				return a
			}
			plan := upgradetypes.Plan{Name: "v3.0.0.rc4", Height: 2}
			before := open()
			ctx := before.NewUncachedContext(false, cmtproto.Header{Height: 1, Time: time.Unix(1700000000, 0).UTC()})
			vm := before.ModuleManager().GetVersionMap()
			require.NoError(t, before.UpgradeKeeper.SetModuleVersionMap(ctx, vm))

			// Seed RC3 amounts explicitly, including non-default governance settings.
			oldUnit := sdk.NewCoin("umec", math.NewIntWithDecimal(1, 18))
			ra := rollapptypes.NewParams(42, 7200, 600, oldUnit, tc.bond, rollapptypes.TEEConfig{PolicyQuery: "custom"})
			seq := sequencertypes.NewParams(tc.notice, math.LegacyMustNewDecFromStr("0.025"), oldUnit, 2, 150, 750)
			before.RollappKeeper.SetParams(ctx, ra)
			before.SequencerKeeper.SetParams(ctx, seq)

			// Existing bonds and scheduled events are not global parameters.
			r := rollapptypes.Rollapp{RollappId: "mecheckin_100-1", MinSequencerBond: sdk.NewCoins(tc.bond)}
			before.RollappKeeper.IndicateLiveness(ctx, &r)
			before.RollappKeeper.SetRollapp(ctx, r)
			s := sequencertypes.Sequencer{Address: sdk.AccAddress(make([]byte, 20)).String(), RollappId: r.RollappId,
				Status: sequencertypes.Bonded, Tokens: sdk.NewCoins(tc.bond.Add(tc.bond))}
			before.SequencerKeeper.StartNoticePeriod(ctx, &s)
			before.SequencerKeeper.SetSequencer(ctx, s)
			require.NoError(t, before.UpgradeKeeper.ScheduleUpgrade(ctx, plan))
			require.Equal(t, plan.Height-1, before.CommitMultiStore().Commit().Version)
			require.NoError(t, before.UpgradeKeeper.DumpUpgradeInfoToDisk(plan.Height, plan))
			require.NoError(t, before.Close())

			rc4 := open()
			require.True(t, rc4.UpgradeKeeper.HasHandler(plan.Name))
			ctx = rc4.NewUncachedContext(false, cmtproto.Header{Height: plan.Height}).WithHeaderInfo(header.Info{Height: plan.Height})
			require.Equal(t, ra, rc4.RollappKeeper.GetParams(ctx))
			require.Equal(t, seq, rc4.SequencerKeeper.GetParams(ctx))
			_, err := rc4.PreBlocker(ctx, nil)
			require.NoError(t, err)
			require.Equal(t, plan.Height, rc4.CommitMultiStore().Commit().Version)
			require.NoError(t, rc4.Close())

			after := open()
			defer after.Close()
			ctx = after.NewUncachedContext(false, cmtproto.Header{Height: plan.Height + 1})
			done, err := after.UpgradeKeeper.GetDoneHeight(ctx, plan.Name)
			require.NoError(t, err)
			require.Equal(t, plan.Height, done)
			gotVM, err := after.UpgradeKeeper.GetModuleVersionMap(ctx)
			require.NoError(t, err)
			require.Equal(t, vm, gotVM)

			oneMEC := sdk.NewInt64Coin("umec", 100_000_000)
			ra.AppRegistrationFee, ra.MinSequencerBondGlobal = oneMEC, oneMEC
			ra.LivenessSlashBlocks, ra.LivenessSlashInterval = 6000, 500
			seq.NoticePeriod, seq.LivenessSlashMinAbsolute = 24*time.Hour, oneMEC
			require.Equal(t, ra, after.RollappKeeper.GetParams(ctx))
			require.Equal(t, seq, after.SequencerKeeper.GetParams(ctx))
			require.Equal(t, tc.bond, after.RollappKeeper.MinBond(ctx, r.RollappId))
			require.Equal(t, r.LivenessEventHeight, after.RollappKeeper.MustGetRollapp(ctx, r.RollappId).LivenessEventHeight)
			require.Equal(t, []rollapptypes.LivenessEvent{{RollappId: r.RollappId, HubHeight: r.LivenessEventHeight}}, after.RollappKeeper.GetLivenessEvents(ctx, nil))
			notices, err := after.SequencerKeeper.NoticeQueue(ctx, nil)
			require.NoError(t, err)
			require.Equal(t, []sequencertypes.Sequencer{s}, notices)
		})
	}
}

func TestV3RC4InvalidParamsDoNotPartiallyMigrate(t *testing.T) {
	a := apptesting.Setup(t)
	defer a.Close()
	ctx := a.NewContext(false).WithBlockHeight(2).WithHeaderInfo(header.Info{Height: 2})
	plan := upgradetypes.Plan{Name: "v3.0.0.rc4", Height: 2}
	ra := a.RollappKeeper.GetParams(ctx).WithLivenessSlashBlocks(7200)
	seq := a.SequencerKeeper.GetParams(ctx)
	seq.NoticePeriod = 7 * 24 * time.Hour
	seq.DishonorKickThreshold = 0
	a.RollappKeeper.SetParams(ctx, ra)
	a.SequencerKeeper.SetParams(ctx, seq)
	require.NoError(t, a.UpgradeKeeper.ScheduleUpgrade(ctx, plan))
	_, err := a.PreBlocker(ctx, nil)
	require.ErrorContains(t, err, "0 kick threshold")
	require.Equal(t, ra, a.RollappKeeper.GetParams(ctx))
	require.Equal(t, seq, a.SequencerKeeper.GetParams(ctx))
	done, err := a.UpgradeKeeper.GetDoneHeight(ctx, plan.Name)
	require.NoError(t, err)
	require.Zero(t, done)
}
