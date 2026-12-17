package v3rc4

import (
	"context"
	"fmt"
	"time"

	upgradetypes "cosmossdk.io/x/upgrade/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"

	"github.com/openmetaearth/me-hub/app/params"
	"github.com/openmetaearth/me-hub/app/upgrades"
)

func CreateUpgradeHandler(mm *module.Manager, configurator module.Configurator, keepers *upgrades.UpgradeKeepers) upgradetypes.UpgradeHandler {
	return func(goCtx context.Context, _ upgradetypes.Plan, fromVM module.VersionMap) (module.VersionMap, error) {
		ctx := sdk.UnwrapSDKContext(goCtx)
		migrations, err := mm.RunMigrations(ctx, configurator, fromVM)
		if err != nil {
			return nil, err
		}
		if keepers == nil || keepers.RollappKeeper == nil || keepers.SequencerKeeper == nil {
			return nil, fmt.Errorf("%s requires rollapp and sequencer keepers", UpgradeName)
		}

		// Pin the RC4 values independently of future genesis defaults. Only these
		// global fields change; per-rollapp bonds and queued deadlines stay intact.
		oneMEC := sdk.NewInt64Coin(params.BaseDenom, 100_000_000)
		rollapp := keepers.RollappKeeper.GetParams(ctx)
		rollapp.AppRegistrationFee = oneMEC
		rollapp.MinSequencerBondGlobal = oneMEC
		rollapp.LivenessSlashBlocks = 6000
		rollapp.LivenessSlashInterval = 500
		if err := rollapp.ValidateBasic(); err != nil {
			return nil, fmt.Errorf("%s: validate rollapp params: %w", UpgradeName, err)
		}

		sequencer := keepers.SequencerKeeper.GetParams(ctx)
		// RC3 may have inherited the v2 unbonding time instead of the 7-day default.
		sequencer.NoticePeriod = 24 * time.Hour
		sequencer.LivenessSlashMinAbsolute = oneMEC
		if err := sequencer.ValidateBasic(); err != nil {
			return nil, fmt.Errorf("%s: validate sequencer params: %w", UpgradeName, err)
		}
		if err := keepers.SequencerKeeper.ValidateParams(ctx, sequencer); err != nil {
			return nil, fmt.Errorf("%s: validate sequencer params: %w", UpgradeName, err)
		}

		keepers.RollappKeeper.SetParams(ctx, rollapp)
		keepers.SequencerKeeper.SetParams(ctx, sequencer)
		ctx.Logger().Info("updated rollapp and sequencer parameters", "upgrade", UpgradeName)
		return migrations, nil
	}
}
