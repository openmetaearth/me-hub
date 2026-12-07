package wupgrade

import (
	"context"
	"encoding/json"
	"fmt"

	abci "github.com/cometbft/cometbft/abci/types"
	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"
	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"
	"github.com/grpc-ecosystem/grpc-gateway/runtime"
	"github.com/spf13/cobra"

	"github.com/openmetaearth/me-hub/x/wupgrade/types"
)

var (
	_ module.AppModule           = AppModule{}
	_ module.HasGenesis          = AppModule{}
	_ module.BeginBlockAppModule = AppModule{}
	_ module.EndBlockAppModule   = AppModule{}
)

type AppModuleBasic struct{}

func (AppModuleBasic) Name() string                                { return types.ModuleName }
func (AppModuleBasic) RegisterLegacyAminoCodec(*codec.LegacyAmino) {}
func (AppModuleBasic) GetTxCmd() *cobra.Command                    { return nil }
func (AppModuleBasic) RegisterInterfaces(r codectypes.InterfaceRegistry) {
	types.RegisterInterfaces(r)
}

func (AppModuleBasic) GetQueryCmd() *cobra.Command {
	root := &cobra.Command{Use: types.ModuleName, Short: "Time-based upgrade queries", RunE: client.ValidateCmd}
	pending := &cobra.Command{
		Use:   "pending",
		Short: "Query the pending time-based upgrade plan",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}
			res, err := types.NewQueryClient(ctx).PendingTimeUpgrade(cmd.Context(), &types.QueryPendingTimeUpgradeRequest{})
			if err != nil {
				return err
			}
			return ctx.PrintProto(res)
		},
	}
	flags.AddQueryFlagsToCmd(pending)
	root.AddCommand(pending)
	return root
}

func (AppModuleBasic) RegisterGRPCGatewayRoutes(c client.Context, mux *runtime.ServeMux) {
	if err := types.RegisterQueryHandlerClient(context.Background(), mux, types.NewQueryClient(c)); err != nil {
		panic(err)
	}
}

func (AppModuleBasic) DefaultGenesis(cdc codec.JSONCodec) json.RawMessage {
	return cdc.MustMarshalJSON(&types.GenesisState{})
}

func (AppModuleBasic) ValidateGenesis(cdc codec.JSONCodec, _ client.TxEncodingConfig, bz json.RawMessage) error {
	if len(bz) == 0 { // genesis from before wupgrade
		return nil
	}
	var gs types.GenesisState
	if err := cdc.UnmarshalJSON(bz, &gs); err != nil {
		return err
	}
	if gs.Pending != nil {
		return gs.Pending.Validate()
	}
	return nil
}

type AppModule struct {
	AppModuleBasic
	keeper Keeper
}

func NewAppModule(k Keeper) AppModule      { return AppModule{keeper: k} }
func (AppModule) ConsensusVersion() uint64 { return 1 }

// BeginBlock mirrors the native early-binary guard while there is only a time plan.
// HasHandler is binary-local: only abort the wrong process, never mutate state based on it.
func (am AppModule) BeginBlock(ctx sdk.Context, _ abci.RequestBeginBlock) {
	p, err := am.keeper.pending(ctx)
	if err != nil {
		panic(err)
	}
	if p != nil && am.keeper.upgrades.HasHandler(p.Name) {
		panic(fmt.Sprintf("binary updated before time upgrade %q resolved: run the previous binary", p.Name))
	}
}

func (am AppModule) EndBlock(ctx sdk.Context, _ abci.RequestEndBlock) []abci.ValidatorUpdate {
	if err := am.keeper.EndBlock(ctx); err != nil {
		panic(err)
	}
	return nil
}

func (am AppModule) RegisterServices(cfg module.Configurator) {
	types.RegisterMsgServer(cfg.MsgServer(), am.keeper)
	types.RegisterQueryServer(cfg.QueryServer(), am.keeper)
}

func (am AppModule) InitGenesis(ctx sdk.Context, cdc codec.JSONCodec, bz json.RawMessage) []abci.ValidatorUpdate {
	var gs types.GenesisState
	cdc.MustUnmarshalJSON(bz, &gs)
	if gs.Pending != nil {
		if err := gs.Pending.Validate(); err != nil {
			panic(err)
		}
		if err := am.keeper.setPending(ctx, gs.Pending); err != nil {
			panic(err)
		}
	}
	return nil
}

func (am AppModule) ExportGenesis(ctx sdk.Context, cdc codec.JSONCodec) json.RawMessage {
	p, err := am.keeper.pending(ctx)
	if err != nil {
		panic(err)
	}
	return cdc.MustMarshalJSON(&types.GenesisState{Pending: p})
}
