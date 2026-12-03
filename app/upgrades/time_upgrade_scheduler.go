package upgrades

import (
	"context"

	storetypes "cosmossdk.io/store/types"
	upgradetypes "cosmossdk.io/x/upgrade/types"
	"github.com/cosmos/cosmos-sdk/types/module"

	wupgradetypes "github.com/openmetaearth/me-hub/x/wupgrade/types"
)

// TimeUpgradeScheduler is the one-time height upgrade for an existing v3 chain.
// Do not change a previously deployed v3 upgrade's store loader to add this store.
var TimeUpgradeScheduler = Upgrade{
	Name:          "enable-time-upgrades",
	StoreUpgrades: storetypes.StoreUpgrades{Added: []string{wupgradetypes.ModuleName}},
	CreateHandler: func(mm *module.Manager, cfg module.Configurator, _ *UpgradeKeepers) upgradetypes.UpgradeHandler {
		return func(ctx context.Context, _ upgradetypes.Plan, fromVM module.VersionMap) (module.VersionMap, error) {
			return mm.RunMigrations(ctx, cfg, fromVM)
		}
	},
}
