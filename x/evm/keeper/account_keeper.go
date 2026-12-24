package keeper

import (
	"context"

	storetypes "cosmossdk.io/store/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/ethereum/go-ethereum/common"
	ethermint "github.com/evmos/ethermint/types"
	evmtypes "github.com/evmos/ethermint/x/evm/types"
)

// contractAccountKeeper lets Ethermint set a code hash on a BaseAccount without
// changing the account type used by the rest of the app for ordinary accounts.
type contractAccountKeeper struct {
	evmtypes.AccountKeeper
	storeKey storetypes.StoreKey
}

func NewContractAccountKeeper(ak evmtypes.AccountKeeper, storeKey storetypes.StoreKey) evmtypes.AccountKeeper {
	return contractAccountKeeper{AccountKeeper: ak, storeKey: storeKey}
}

// contractCandidate is only an in-memory view. SetAccount unwraps it before
// handing it to the underlying keeper for protobuf encoding.
type contractCandidate struct {
	*ethermint.EthAccount
}

func asContractCandidate(account sdk.AccountI) sdk.AccountI {
	base, ok := account.(*authtypes.BaseAccount)
	if !ok {
		return account
	}
	return &contractCandidate{&ethermint.EthAccount{
		BaseAccount: base,
		CodeHash:    common.BytesToHash(evmtypes.EmptyCodeHash).Hex(),
	}}
}

func (k contractAccountKeeper) GetAccount(ctx context.Context, addr sdk.AccAddress) sdk.AccountI {
	account := k.AccountKeeper.GetAccount(ctx, addr)
	if _, ok := account.(*authtypes.BaseAccount); ok {
		// Legacy virtual contracts can be BaseAccounts: Ethermint resolves their
		// synthetic code via its virtual-contract fallback for non-EthAccounts.
		store := sdk.UnwrapSDKContext(ctx).KVStore(k.storeKey)
		if store.Has(evmtypes.VirtualFrontierContractKey(common.BytesToAddress(addr))) {
			return account
		}
	}
	return asContractCandidate(account)
}

func (k contractAccountKeeper) NewAccountWithAddress(ctx context.Context, addr sdk.AccAddress) sdk.AccountI {
	return asContractCandidate(k.AccountKeeper.NewAccountWithAddress(ctx, addr))
}

func (k contractAccountKeeper) SetAccount(ctx context.Context, account sdk.AccountI) {
	if candidate, ok := account.(*contractCandidate); ok {
		if candidate.Type() == ethermint.AccountTypeContract {
			account = candidate.EthAccount
		} else {
			account = candidate.BaseAccount
		}
	}
	k.AccountKeeper.SetAccount(ctx, account)
}
