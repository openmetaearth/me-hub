package v3rc7

import "github.com/openmetaearth/me-hub/app/upgrades"

const UpgradeName = "v3.0.0.rc7"

var Upgrade = upgrades.Upgrade{
	Name:          UpgradeName,
	CreateHandler: CreateUpgradeHandler,
}
