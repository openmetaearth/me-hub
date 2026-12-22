package v3rc6

import "github.com/openmetaearth/me-hub/app/upgrades"

const UpgradeName = "v3.0.0.rc6"

var Upgrade = upgrades.Upgrade{
	Name:          UpgradeName,
	CreateHandler: CreateUpgradeHandler,
}
