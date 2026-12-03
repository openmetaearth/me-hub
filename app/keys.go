package app

import (
	storetypes "cosmossdk.io/store/types"
	evidencetypes "cosmossdk.io/x/evidence/types"
	"cosmossdk.io/x/feegrant"
	nftkeeper "cosmossdk.io/x/nft/keeper"
	upgradetypes "cosmossdk.io/x/upgrade/types"
	wasmtypes "github.com/CosmWasm/wasmd/x/wasm/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	authzkeeper "github.com/cosmos/cosmos-sdk/x/authz/keeper"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	consensusparamtypes "github.com/cosmos/cosmos-sdk/x/consensus/types"
	crisistypes "github.com/cosmos/cosmos-sdk/x/crisis/types"
	distrtypes "github.com/cosmos/cosmos-sdk/x/distribution/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	minttypes "github.com/cosmos/cosmos-sdk/x/mint/types"
	paramstypes "github.com/cosmos/cosmos-sdk/x/params/types"
	slashingtypes "github.com/cosmos/cosmos-sdk/x/slashing/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
	packetforwardtypes "github.com/cosmos/ibc-apps/middleware/packet-forward-middleware/v8/packetforward/types"
	capabilitytypes "github.com/cosmos/ibc-go/modules/capability/types"
	ibctransfertypes "github.com/cosmos/ibc-go/v8/modules/apps/transfer/types"
	ibcexported "github.com/cosmos/ibc-go/v8/modules/core/exported"
	evmtypes "github.com/evmos/ethermint/x/evm/types"
	feemarkettypes "github.com/evmos/ethermint/x/feemarket/types"
	bsctypes "github.com/openmetaearth/me-hub/x/bsc/types"
	daotypes "github.com/openmetaearth/me-hub/x/dao/types"
	delayedacktypes "github.com/openmetaearth/me-hub/x/delayedack/types"
	didtypes "github.com/openmetaearth/me-hub/x/did/types"
	eibcmoduletypes "github.com/openmetaearth/me-hub/x/eibc/types"
	kyctypes "github.com/openmetaearth/me-hub/x/kyc/types"
	lightclientmoduletypes "github.com/openmetaearth/me-hub/x/lightclient/types"
	megrouptypes "github.com/openmetaearth/me-hub/x/megroup/types"
	regiongovtypes "github.com/openmetaearth/me-hub/x/regiongov/types"
	rollappmoduletypes "github.com/openmetaearth/me-hub/x/rollapp/types"
	sequencermoduletypes "github.com/openmetaearth/me-hub/x/sequencer/types"
	trontypes "github.com/openmetaearth/me-hub/x/tron/types"
	wupgradetypes "github.com/openmetaearth/me-hub/x/wupgrade/types"
)

// GenerateKeys generates new keys (KV Store, Transient store, and memory store).
func (a *AppKeepers) GenerateKeys() {
	// Define what keys will be used in the cosmos-sdk key/value store.
	// Cosmos-SDK modules each have a "key" that allows the application to reference what they've stored on the chain.
	a.keys = KVStoreKeys

	// Define transient store keys
	a.tkeys = storetypes.NewTransientStoreKeys(paramstypes.TStoreKey, evmtypes.TransientKey, feemarkettypes.TransientKey)

	// MemKeys are for information that is stored only in RAM.
	a.memKeys = storetypes.NewMemoryStoreKeys(capabilitytypes.MemStoreKey, eibcmoduletypes.MemStoreKey)
}

// GetSubspace gets existing substore from keeper.
func (a *AppKeepers) GetSubspace(moduleName string) paramstypes.Subspace {
	subspace, _ := a.ParamsKeeper.GetSubspace(moduleName)
	return subspace
}

// GetKVStoreKeys gets KV Store keys.
func (a *AppKeepers) GetKVStoreKeys() map[string]*storetypes.KVStoreKey {
	return a.keys
}

// GetTransientStoreKey gets Transient Store keys.
func (a *AppKeepers) GetTransientStoreKey() map[string]*storetypes.TransientStoreKey {
	return a.tkeys
}

// GetMemoryStoreKey get memory Store keys.
func (a *AppKeepers) GetMemoryStoreKey() map[string]*storetypes.MemoryStoreKey {
	return a.memKeys
}

// GetKey returns the KVStoreKey for the provided store key.
//
// NOTE: This is solely to be used for testing purposes.
func (a *AppKeepers) GetKey(storeKey string) *storetypes.KVStoreKey {
	return a.keys[storeKey]
}

// GetTKey returns the TransientStoreKey for the provided store key.
//
// NOTE: This is solely to be used for testing purposes.
func (a *AppKeepers) GetTKey(storeKey string) *storetypes.TransientStoreKey {
	return a.tkeys[storeKey]
}

// GetMemKey returns the MemStoreKey for the provided mem key.
//
// NOTE: This is solely used for testing purposes.
func (a *AppKeepers) GetMemKey(storeKey string) *storetypes.MemoryStoreKey {
	return a.memKeys[storeKey]
}

var KVStoreKeys = storetypes.NewKVStoreKeys(
	authtypes.StoreKey,
	authzkeeper.StoreKey,
	banktypes.StoreKey,
	stakingtypes.StoreKey,
	minttypes.StoreKey,
	distrtypes.StoreKey,
	slashingtypes.StoreKey,
	govtypes.StoreKey,
	paramstypes.StoreKey,
	ibcexported.StoreKey,
	upgradetypes.StoreKey,
	wupgradetypes.ModuleName,
	feegrant.StoreKey,
	evidencetypes.StoreKey,
	ibctransfertypes.StoreKey,
	capabilitytypes.StoreKey,
	crisistypes.StoreKey,
	consensusparamtypes.StoreKey,
	rollappmoduletypes.StoreKey,
	sequencermoduletypes.StoreKey,
	packetforwardtypes.StoreKey,
	delayedacktypes.StoreKey,
	eibcmoduletypes.StoreKey,
	lightclientmoduletypes.StoreKey,
	// ethermint keys
	evmtypes.StoreKey,
	feemarkettypes.StoreKey,
	// did keys
	didtypes.StoreKey,
	kyctypes.StoreKey,
	// me keys
	daotypes.StoreKey,
	nftkeeper.StoreKey,
	wasmtypes.StoreKey,
	// megroup
	megrouptypes.StoreKey,
	regiongovtypes.StoreKey,
	// gravity bridge
	bsctypes.StoreKey,
	trontypes.StoreKey,
)
