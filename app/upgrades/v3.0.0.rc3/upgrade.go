package v3rc3

import (
	"context"
	"fmt"

	upgradetypes "cosmossdk.io/x/upgrade/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"

	"github.com/openmetaearth/me-hub/app/upgrades"
)

func CreateUpgradeHandler(mm *module.Manager, configurator module.Configurator, keepers *upgrades.UpgradeKeepers) upgradetypes.UpgradeHandler {
	return func(goCtx context.Context, _ upgradetypes.Plan, fromVM module.VersionMap) (module.VersionMap, error) {
		ctx := sdk.UnwrapSDKContext(goCtx)
		migrations, err := mm.RunMigrations(ctx, configurator, fromVM)
		if err != nil {
			return nil, err
		}
		if keepers.WNFTKeeper == nil {
			return nil, fmt.Errorf("WNFT keeper is required for %s", UpgradeName)
		}
		if err := keepers.WNFTKeeper.SetFixedDepositCertificateClass(ctx); err != nil {
			return nil, err
		}
		ctx.Logger().Info("initialized fixed deposit certificate class", "upgrade", UpgradeName)
		return migrations, nil
	}
}
