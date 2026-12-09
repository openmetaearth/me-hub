package v3rc3

import "github.com/openmetaearth/me-hub/app/upgrades"

const UpgradeName = "v3.0.0.rc3"

var Upgrade = upgrades.Upgrade{
	Name:          UpgradeName,
	CreateHandler: CreateUpgradeHandler,
}
