package v2020 //nolint:revive

import (
	storetypes "github.com/cosmos/cosmos-sdk/store/types"

	"github.com/openmetaearth/me-hub/app/upgrades"
	wupgradetypes "github.com/openmetaearth/me-hub/x/wupgrade/types"
)

const UpgradeName = "v2.0.20"

var Upgrade = upgrades.Upgrade{
	Name:          UpgradeName,
	CreateHandler: CreateUpgradeHandler,
	StoreUpgrades: storetypes.StoreUpgrades{Added: []string{wupgradetypes.ModuleName}},
}
