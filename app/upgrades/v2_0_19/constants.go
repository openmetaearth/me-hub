package v2_0_19 //nolint:revive

import "github.com/openmetaearth/me-hub/app/upgrades"

const UpgradeName = "v2.0.19"

var Upgrade = upgrades.Upgrade{
	Name:          UpgradeName,
	CreateHandler: CreateUpgradeHandler,
	// No KV stores are added, renamed, or removed in this release.
}
