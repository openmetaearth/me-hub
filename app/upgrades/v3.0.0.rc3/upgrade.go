package v3rc3

import (
	"context"

	upgradetypes "cosmossdk.io/x/upgrade/types"
	"github.com/cosmos/cosmos-sdk/types/module"

	"github.com/openmetaearth/me-hub/app/upgrades"
)

const UpgradeName = "v3.0.0.rc3"

var Upgrade = upgrades.Upgrade{
	Name:          UpgradeName,
	CreateHandler: CreateUpgradeHandler,
}

// CreateUpgradeHandler leaves RC2 state and module versions unchanged.
func CreateUpgradeHandler(*module.Manager, module.Configurator, *upgrades.UpgradeKeepers) upgradetypes.UpgradeHandler {
	return func(_ context.Context, _ upgradetypes.Plan, fromVM module.VersionMap) (module.VersionMap, error) {
		return fromVM, nil
	}
}
