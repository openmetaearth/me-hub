package v3rc5

import "github.com/openmetaearth/me-hub/app/upgrades"

const UpgradeName = "v3.0.0.rc5"

var Upgrade = upgrades.Upgrade{
	Name:          UpgradeName,
	CreateHandler: CreateUpgradeHandler,
}
