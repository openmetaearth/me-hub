package v3rc4

import "github.com/openmetaearth/me-hub/app/upgrades"

const UpgradeName = "v3.0.0.rc4"

var Upgrade = upgrades.Upgrade{
	Name:          UpgradeName,
	CreateHandler: CreateUpgradeHandler,
}
