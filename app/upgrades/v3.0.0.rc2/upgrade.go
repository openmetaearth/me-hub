package v3rc2

import (
	"context"
	"fmt"

	storetypes "cosmossdk.io/store/types"
	upgradetypes "cosmossdk.io/x/upgrade/types"
	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/types/module"

	"github.com/openmetaearth/me-hub/app/upgrades"
	wupgradetypes "github.com/openmetaearth/me-hub/x/wupgrade/types"
)

const UpgradeName = "v3.0.0.rc2"

var Upgrade = upgrades.Upgrade{
	Name:           UpgradeName,
	CreateHandler:  CreateUpgradeHandler,
	NewStoreLoader: rc2StoreLoader,
}

// LegacyTimeUpgrade keeps existing plans valid; new upgrades should use UpgradeName.
var LegacyTimeUpgrade = upgrades.Upgrade{
	Name:           "enable-time-upgrades",
	CreateHandler:  CreateUpgradeHandler,
	NewStoreLoader: rc2StoreLoader,
}

// CreateUpgradeHandler initializes wupgrade only if it is absent from the on-chain version map.
func CreateUpgradeHandler(mm *module.Manager, cfg module.Configurator, _ *upgrades.UpgradeKeepers) upgradetypes.UpgradeHandler {
	return func(ctx context.Context, _ upgradetypes.Plan, fromVM module.VersionMap) (module.VersionMap, error) {
		return mm.RunMigrations(ctx, cfg, fromVM)
	}
}

func rc2StoreLoader(height int64) baseapp.StoreLoader {
	return func(ms storetypes.CommitMultiStore) error {
		last := ms.LastCommitID().Version
		if last+1 != height {
			return baseapp.DefaultStoreLoader(ms)
		}
		// The module version map isn't readable until the stores are loaded.
		// Use the last commit's store names, not the keys mounted by the new binary.
		if last > 0 {
			reader, ok := ms.(interface {
				GetCommitInfo(int64) (*storetypes.CommitInfo, error)
			})
			if !ok {
				return fmt.Errorf("RC2: multistore %T does not expose commit info", ms)
			}
			info, err := reader.GetCommitInfo(last)
			if err != nil {
				return fmt.Errorf("RC2: read commit info at height %d: %w", last, err)
			}
			for _, s := range info.StoreInfos {
				if s.Name == wupgradetypes.ModuleName {
					// Declaring an existing IAVL store Added would reset its initial version.
					return baseapp.DefaultStoreLoader(ms)
				}
			}
		}
		return ms.LoadLatestVersionAndUpgrade(&storetypes.StoreUpgrades{Added: []string{wupgradetypes.ModuleName}})
	}
}
