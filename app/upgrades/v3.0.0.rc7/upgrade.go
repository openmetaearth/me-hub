package v3rc7

import (
	"context"

	upgradetypes "cosmossdk.io/x/upgrade/types"
	"github.com/cosmos/cosmos-sdk/types/module"

	"github.com/openmetaearth/me-hub/app/upgrades"
)

const UpgradeName = "v3.0.0.rc7"

var Upgrade = upgrades.Upgrade{
	Name:          UpgradeName,
	CreateHandler: CreateUpgradeHandler,
}

// CreateUpgradeHandler runs SDK module migrations without repeating RC6's NFT migration.
func CreateUpgradeHandler(mm *module.Manager, cfg module.Configurator, _ *upgrades.UpgradeKeepers) upgradetypes.UpgradeHandler {
	return func(ctx context.Context, _ upgradetypes.Plan, fromVM module.VersionMap) (module.VersionMap, error) {
		return mm.RunMigrations(ctx, cfg, fromVM)
	}
}
