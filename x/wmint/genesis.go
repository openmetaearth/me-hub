package wmint

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"

	abci "github.com/cometbft/cometbft/abci/types"
	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/codec"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"
	minttypes "github.com/cosmos/cosmos-sdk/x/mint/types"

	"github.com/openmetaearth/me-hub/x/wmint/types"
)

type decodedGenesis struct {
	base   *minttypes.GenesisState
	minted int64
	last   int64
	height int64
}

func mintGenesis(base *minttypes.GenesisState, minted, perBlock, height int64) *types.GenesisState {
	return &types.GenesisState{
		Minter:             &base.Minter,
		Params:             &base.Params,
		MintedAmount:       strconv.FormatInt(minted, 10),
		PerBlockMintAmount: strconv.FormatInt(perBlock, 10),
		IssuanceHeight:     strconv.FormatInt(height, 10),
	}
}

func (AppModuleBasic) DefaultGenesis(cdc codec.JSONCodec) json.RawMessage {
	return cdc.MustMarshalJSON(mintGenesis(minttypes.DefaultGenesisState(), 0, 0, 0))
}

// All three fields are required, even for a zero-height import: an old export
// and a fresh chain cannot be distinguished by the SDK mint fields alone.
func decodeGenesis(cdc codec.JSONCodec, data json.RawMessage) (decodedGenesis, error) {
	var gs types.GenesisState
	if err := cdc.UnmarshalJSON(data, &gs); err != nil {
		return decodedGenesis{}, err
	}
	if gs.Minter == nil || gs.Params == nil {
		return decodedGenesis{}, errors.New("mint genesis: missing minter or params")
	}
	if gs.Minter.Inflation.IsNil() || gs.Minter.AnnualProvisions.IsNil() {
		return decodedGenesis{}, errors.New("mint genesis: missing minter inflation or annual provisions")
	}
	base := minttypes.NewGenesisState(*gs.Minter, *gs.Params)
	if err := minttypes.ValidateGenesis(*base); err != nil {
		return decodedGenesis{}, err
	}
	minted, e1 := strconv.ParseUint(gs.MintedAmount, 10, 63)
	last, e2 := strconv.ParseUint(gs.PerBlockMintAmount, 10, 63)
	height, e3 := strconv.ParseUint(gs.IssuanceHeight, 10, 63)
	if e1 != nil || e2 != nil || e3 != nil {
		return decodedGenesis{}, errors.New("mint genesis: minted_amount, per_block_mint_amount and issuance_height must be explicit nonnegative decimal integers; recover missing history from the source chain")
	}
	if minted > types.TotalMintCoinsAmount || last > minted || (height == 0 && minted != 0) {
		return decodedGenesis{}, fmt.Errorf("mint genesis: inconsistent issuance history (minted=%d, last=%d, height=%d)", minted, last, height)
	}
	return decodedGenesis{base: base, minted: int64(minted), last: int64(last), height: int64(height)}, nil
}

func (AppModuleBasic) ValidateGenesis(cdc codec.JSONCodec, _ client.TxEncodingConfig, data json.RawMessage) error {
	_, err := decodeGenesis(cdc, data)
	return err
}

// Also override the genesis basics promoted by the embedded SDK AppModule.
func (AppModule) DefaultGenesis(cdc codec.JSONCodec) json.RawMessage {
	return AppModuleBasic{}.DefaultGenesis(cdc)
}

func (AppModule) ValidateGenesis(cdc codec.JSONCodec, cfg client.TxEncodingConfig, data json.RawMessage) error {
	return AppModuleBasic{}.ValidateGenesis(cdc, cfg, data)
}

func (am AppModule) InitGenesis(ctx sdk.Context, cdc codec.JSONCodec, data json.RawMessage) []abci.ValidatorUpdate {
	decoded, err := decodeGenesis(cdc, data)
	if err != nil {
		panic(err)
	}
	updates := am.AppModule.InitGenesis(ctx, cdc, cdc.MustMarshalJSON(decoded.base))
	am.keeper.SetMintedCoinAmount(ctx, *big.NewInt(decoded.minted))
	am.keeper.SetPerBlockMintCoinAmount(ctx, *big.NewInt(decoded.last))
	// BaseApp sets the InitChain context height to zero for initial_height=1,
	// otherwise to initial_height (the first block, not the last completed one).
	previous := max(ctx.BlockHeight()-1, 0)
	am.keeper.SetIssuanceHeightOffset(ctx, decoded.height-previous)
	return updates
}

func (am AppModule) ExportGenesis(ctx sdk.Context, cdc codec.JSONCodec) json.RawMessage {
	minted := am.keeper.GetMintedCoinAmount(ctx)
	last := am.keeper.GetPerBlockMintCoinAmount(ctx)
	if !minted.IsInt64() || !last.IsInt64() {
		panic("mint genesis: issuance amount out of range")
	}
	return cdc.MustMarshalJSON(mintGenesis(am.keeper.Keeper.ExportGenesis(ctx), minted.Int64(), last.Int64(), am.keeper.IssuanceHeight(ctx, ctx.BlockHeight())))
}

func (am AppModule) GenerateGenesisState(sim *module.SimulationState) {
	am.AppModule.GenerateGenesisState(sim)
	var base minttypes.GenesisState
	sim.Cdc.MustUnmarshalJSON(sim.GenState[minttypes.ModuleName], &base)
	sim.GenState[minttypes.ModuleName] = sim.Cdc.MustMarshalJSON(mintGenesis(&base, 0, 0, 0))
}
