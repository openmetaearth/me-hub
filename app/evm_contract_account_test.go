package app_test

import (
	"math/big"
	"testing"

	"cosmossdk.io/log"
	sdkmath "cosmossdk.io/math"
	tmproto "github.com/cometbft/cometbft/proto/tendermint/types"
	dbm "github.com/cosmos/cosmos-db"
	"github.com/cosmos/cosmos-sdk/testutil/sims"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	ethermint "github.com/evmos/ethermint/types"
	"github.com/evmos/ethermint/x/evm/statedb"
	evmtypes "github.com/evmos/ethermint/x/evm/types"
	"github.com/stretchr/testify/require"

	"github.com/openmetaearth/me-hub/app"
	"github.com/openmetaearth/me-hub/app/params"
)

func TestEVMContractCodePersists(t *testing.T) {
	for _, tc := range []struct {
		name          string
		prefundTarget bool
	}{
		{name: "fresh address"},
		{name: "prefunded BaseAccount", prefundTarget: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := app.New(log.NewNopLogger(), dbm.NewMemDB(), nil, true, nil, t.TempDir(), 0,
				app.MakeEncodingConfig(), sims.AppOptionsMap{"skip-wasm-init": true})
			t.Cleanup(func() { require.NoError(t, a.Close()) })
			ctx := a.NewUncachedContext(false, tmproto.Header{Height: 1})
			evmParams := evmtypes.DefaultParams()
			evmParams.EnableCreate = true
			evmParams.EnableCall = true
			evmParams.EvmDenom = params.BaseDenom
			require.NoError(t, a.EvmKeeper.SetParams(ctx, evmParams))
			cfg := &statedb.EVMConfig{
				Params:      evmParams,
				ChainConfig: evmParams.ChainConfig.EthereumConfig(big.NewInt(2404)),
				BaseFee:     new(big.Int),
			}
			txCfg := statedb.NewEmptyTxConfig(common.Hash{})

			deployer := common.HexToAddress("0x1234567890123456789012345678901234567890")
			deployerAddr := sdk.AccAddress(deployer.Bytes())
			deployerAccount := a.AccountKeeper.NewAccountWithAddress(ctx, deployerAddr)
			require.IsType(t, &authtypes.BaseAccount{}, deployerAccount)
			a.AccountKeeper.SetAccount(ctx, deployerAccount)
			contract := crypto.CreateAddress(deployer, 0)
			contractAddr := sdk.AccAddress(contract.Bytes())
			var accountNumber uint64
			funds := sdk.NewCoin(params.BaseDenom, sdkmath.NewInt(100))
			if tc.prefundTarget {
				require.NoError(t, a.BankKeeper.MintCoins(ctx, evmtypes.ModuleName, sdk.NewCoins(funds)))
				require.NoError(t, a.BankKeeper.SendCoinsFromModuleToAccount(ctx, evmtypes.ModuleName, contractAddr, sdk.NewCoins(funds)))
				prefunded := a.AccountKeeper.GetAccount(ctx, contractAddr)
				require.IsType(t, &authtypes.BaseAccount{}, prefunded)
				accountNumber = prefunded.GetAccountNumber()
			}

			// The constructor stores CALLER in slot 0. The runtime returns that slot.
			runtimeCode := common.FromHex("0x60005460005260206000f3")
			initCode := append(common.FromHex("0x33600055600b6010600039600b6000f3"), runtimeCode...)
			creation := ethtypes.NewMessage(deployer, nil, 0, common.Big0, 200_000,
				common.Big0, common.Big0, common.Big0, initCode, nil, false)
			res, err := a.EvmKeeper.ApplyMessageWithConfig(ctx, creation, nil, true, cfg, txCfg)
			require.NoError(t, err)
			require.Empty(t, res.VmError)

			code, err := a.EvmKeeper.Code(ctx, &evmtypes.QueryCodeRequest{Address: contract.Hex()})
			require.NoError(t, err)
			require.Equal(t, runtimeCode, code.Code)
			storedAccount, ok := a.AccountKeeper.GetAccount(ctx, contractAddr).(*ethermint.EthAccount)
			require.True(t, ok, "contract must persist as an Ethermint account")
			require.Equal(t, crypto.Keccak256Hash(runtimeCode), storedAccount.GetCodeHash())
			if tc.prefundTarget {
				require.Equal(t, accountNumber, storedAccount.GetAccountNumber())
				require.Equal(t, funds, a.BankKeeper.GetBalance(ctx, contractAddr, funds.Denom))
			}
			require.IsType(t, &authtypes.BaseAccount{}, a.AccountKeeper.GetAccount(ctx, deployerAddr))

			readOwner := ethtypes.NewMessage(deployer, &contract, 1, common.Big0, 100_000,
				common.Big0, common.Big0, common.Big0, crypto.Keccak256([]byte("owner()"))[:4], nil, true)
			res, err = a.EvmKeeper.ApplyMessageWithConfig(ctx, readOwner, nil, false, cfg, txCfg)
			require.NoError(t, err)
			require.Empty(t, res.VmError)
			require.Equal(t, common.LeftPadBytes(deployer.Bytes(), 32), res.Ret)
		})
	}
}

func TestEVMLegacyVirtualContractCodeRemainsReadable(t *testing.T) {
	a := app.New(log.NewNopLogger(), dbm.NewMemDB(), nil, true, nil, t.TempDir(), 0,
		app.MakeEncodingConfig(), sims.AppOptionsMap{"skip-wasm-init": true})
	t.Cleanup(func() { require.NoError(t, a.Close()) })
	ctx := a.NewUncachedContext(false, tmproto.Header{Height: 1})

	// Older virtual contracts were stored as BaseAccounts and resolved via
	// Ethermint's virtual-contract registry instead of the auth account hash.
	addr := common.HexToAddress("0x1234567890123456789012345678901234567890")
	account := a.AccountKeeper.NewAccountWithAddress(ctx, sdk.AccAddress(addr.Bytes()))
	require.IsType(t, &authtypes.BaseAccount{}, account)
	require.NoError(t, account.SetSequence(1))
	a.AccountKeeper.SetAccount(ctx, account)
	ctx.KVStore(a.GetKey(evmtypes.StoreKey)).Set(evmtypes.VirtualFrontierContractKey(addr), []byte{1})
	a.EvmKeeper.SetCode(ctx, evmtypes.VFBCCodeHash, evmtypes.VFBCCode)

	code, err := a.EvmKeeper.Code(ctx, &evmtypes.QueryCodeRequest{Address: addr.Hex()})
	require.NoError(t, err)
	require.Equal(t, evmtypes.VFBCCode, code.Code)
}
