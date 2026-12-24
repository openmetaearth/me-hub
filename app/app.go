package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"

	autocliv1 "cosmossdk.io/api/cosmos/autocli/v1"
	reflectionv1 "cosmossdk.io/api/cosmos/reflection/v1"
	"cosmossdk.io/client/v2/autocli"
	"cosmossdk.io/core/appmodule"
	"cosmossdk.io/log"
	upgradetypes "cosmossdk.io/x/upgrade/types"
	wasmkeeper "github.com/CosmWasm/wasmd/x/wasm/keeper"
	abci "github.com/cometbft/cometbft/abci/types"
	cometbftjson "github.com/cometbft/cometbft/libs/json"
	cometbftos "github.com/cometbft/cometbft/libs/os"
	dbm "github.com/cosmos/cosmos-db"
	"github.com/cosmos/cosmos-sdk/baseapp"
	"github.com/cosmos/cosmos-sdk/client"
	tmservice "github.com/cosmos/cosmos-sdk/client/grpc/cmtservice"
	nodeservice "github.com/cosmos/cosmos-sdk/client/grpc/node"
	"github.com/cosmos/cosmos-sdk/codec"
	"github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/runtime"
	runtimeservices "github.com/cosmos/cosmos-sdk/runtime/services"
	"github.com/cosmos/cosmos-sdk/server/api"
	"github.com/cosmos/cosmos-sdk/server/config"
	servertypes "github.com/cosmos/cosmos-sdk/server/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/module"
	"github.com/cosmos/cosmos-sdk/version"
	authcodec "github.com/cosmos/cosmos-sdk/x/auth/codec"
	"github.com/cosmos/cosmos-sdk/x/auth/posthandler"
	authtx "github.com/cosmos/cosmos-sdk/x/auth/tx"
	"github.com/cosmos/cosmos-sdk/x/crisis"
	"github.com/cosmos/cosmos-sdk/x/genutil"
	genutiltypes "github.com/cosmos/cosmos-sdk/x/genutil/types"
	minttypes "github.com/cosmos/cosmos-sdk/x/mint/types"
	packetforwardmiddleware "github.com/cosmos/ibc-apps/middleware/packet-forward-middleware/v8/packetforward"
	packetforwardkeeper "github.com/cosmos/ibc-apps/middleware/packet-forward-middleware/v8/packetforward/keeper"
	packetforwardtypes "github.com/cosmos/ibc-apps/middleware/packet-forward-middleware/v8/packetforward/types"
	ibctesting "github.com/cosmos/ibc-go/v8/testing"
	"github.com/evmos/ethermint/server/flags"
	"github.com/gorilla/mux"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/spf13/cast"

	"github.com/openmetaearth/me-hub/app/ante"
	appparams "github.com/openmetaearth/me-hub/app/params"
	"github.com/openmetaearth/me-hub/app/upgrades" //nolint:revive
	v3 "github.com/openmetaearth/me-hub/app/upgrades/v3"
	v3rc2 "github.com/openmetaearth/me-hub/app/upgrades/v3.0.0.rc2"
	v3rc3 "github.com/openmetaearth/me-hub/app/upgrades/v3.0.0.rc3"
	v3rc4 "github.com/openmetaearth/me-hub/app/upgrades/v3.0.0.rc4"
	v3rc6 "github.com/openmetaearth/me-hub/app/upgrades/v3.0.0.rc6"
	v3rc7 "github.com/openmetaearth/me-hub/app/upgrades/v3.0.0.rc7"
	"github.com/openmetaearth/me-hub/docs"
	"github.com/openmetaearth/me-hub/internal/pruning"
	metypes "github.com/openmetaearth/me-hub/types"
	"github.com/openmetaearth/me-hub/types/node"
	gravitykeeper "github.com/openmetaearth/me-hub/x/gravity/keeper"
	gravitytypes "github.com/openmetaearth/me-hub/x/gravity/types"
)

var (
	_ = packetforwardkeeper.DefaultForwardTransferPacketTimeoutTimestamp
	_ = packetforwardmiddleware.AppModule{}
	_ = packetforwardtypes.ErrIntOverflowGenesis

	_ servertypes.Application = (*App)(nil)
	_ runtime.AppI            = (*App)(nil)
	_ ibctesting.TestingApp   = (*App)(nil)

	// DefaultNodeHome default home directories for the application daemon
	DefaultNodeHome string

	// Upgrades contains the upgrade handlers for the application
	Upgrades = []upgrades.Upgrade{
		v3.Upgrade,
		v3rc2.Upgrade,
		v3rc3.Upgrade,
		v3rc4.Upgrade,
		v3rc6.Upgrade,
		v3rc7.Upgrade,
	}
)

func init() {
	userHomeDir, err := os.UserHomeDir()
	if err != nil {
		panic(err)
	}

	DefaultNodeHome = filepath.Join(userHomeDir, "."+appparams.Name)

	// sdk.DefaultPowerReduction = ethermint.PowerReduction
}

// App extends an ABCI application, but with most of its parameters exported.
// They are exported for convenience in creating helper functions, as object
// capabilities aren't needed for testing.
type App struct {
	*baseapp.BaseApp

	cdc               *codec.LegacyAmino
	appCodec          codec.Codec
	txConfig          client.TxConfig
	interfaceRegistry types.InterfaceRegistry

	// keepers
	AppKeepers
	// the module manager
	mm                 *module.Manager
	BasicModuleManager module.BasicManager
	// module configurator
	configurator module.Configurator

	retention       *pruning.Monitor
	metricsRegistry prometheus.Registerer
}

// New returns a reference to an initialized blockchain app
func New(
	logger log.Logger,
	db dbm.DB,
	traceStore io.Writer,
	loadLatest bool,
	skipUpgradeHeights map[int64]bool,
	homePath string,
	invCheckPeriod uint,
	encodingConfig appparams.EncodingConfig,
	appOpts servertypes.AppOptions,
	baseAppOptions ...func(*baseapp.BaseApp),
) *App {
	appCodec := encodingConfig.Codec
	cdc := encodingConfig.Amino
	interfaceRegistry := encodingConfig.InterfaceRegistry

	bApp := baseapp.NewBaseApp(appparams.Name, logger, db, encodingConfig.TxConfig.TxDecoder(), baseAppOptions...)
	bApp.SetCommitMultiStoreTracer(traceStore)
	bApp.SetVersion(version.Version)
	bApp.SetInterfaceRegistry(interfaceRegistry)
	bApp.SetTxEncoder(encodingConfig.TxConfig.TxEncoder())

	app := &App{
		BaseApp:           bApp,
		cdc:               cdc,
		appCodec:          appCodec,
		txConfig:          encodingConfig.TxConfig,
		interfaceRegistry: interfaceRegistry,
		AppKeepers:        AppKeepers{},
	}

	app.GenerateKeys()

	// load state streaming if enabled
	if err := bApp.RegisterStreamingServices(appOpts, KVStoreKeys); err != nil {
		panic(fmt.Errorf("failed to register streaming services: %w", err))
	}

	var wasmOpts []wasmkeeper.Option
	if cast.ToBool(appOpts.Get("telemetry.enabled")) {
		wasmOpts = append(wasmOpts, wasmkeeper.WithVMCacheMetrics(prometheus.DefaultRegisterer))
	}
	app.AppKeepers.InitKeepers(appCodec, cdc, bApp, logger, ModuleAccountAddrs(), appOpts, wasmOpts)
	app.AppKeepers.SetupHooks()
	app.AppKeepers.InitTransferStack()

	/****  Module Options ****/

	// NOTE: we may consider parsing `appOpts` inside module constructors. For the moment
	// we prefer to be more strict in what arguments the modules expect.
	skipGenesisInvariants := cast.ToBool(appOpts.Get(crisis.FlagSkipGenesisInvariants))

	// NOTE: Any module instantiated in the module manager that is later modified
	// must be passed by reference here.
	app.mm = module.NewManager(app.SetupModules(appCodec, bApp, encodingConfig, skipGenesisInvariants)...)
	app.BasicModuleManager = module.NewBasicManagerFromManager(app.mm, map[string]module.AppModuleBasic{
		genutiltypes.ModuleName: genutil.NewAppModuleBasic(GenTxMessageValidator),
	})
	// Amino types are registered once in MakeEncodingConfig. Re-registering here
	// would panic (duplicate names / proto.Message prefix collisions).
	app.BasicModuleManager.RegisterInterfaces(interfaceRegistry)
	app.mm.SetOrderPreBlockers(PreBlockers...)

	// During begin block slashing happens after distr.BeginBlocker so that
	// there is nothing left over in the validator fee pool, so as to keep the
	// CanWithdrawInvariant invariant.
	// NOTE: staking module is required if HistoricalEntries param > 0
	// TODO: use a local partial-order utility to order modules.
	app.mm.SetOrderBeginBlockers(BeginBlockers...)
	app.mm.SetOrderEndBlockers(EndBlockers...)

	// NOTE: The genutils module must occur after staking so that pools are
	// properly initialized with tokens from genesis accounts.
	// NOTE: Capability module must occur first so that it can initialize any capabilities
	// so that other modules that want to create or claim capabilities afterwards in InitChain
	// can do so safely.
	app.mm.SetOrderInitGenesis(InitGenesis...)
	app.mm.RegisterInvariants(app.CrisisKeeper)

	app.configurator = module.NewConfigurator(app.appCodec, app.MsgServiceRouter(), app.GRPCQueryRouter())
	// app.mm.RegisterServices(app.configurator)
	app.RegisterServices(app.configurator)

	// initialize stores
	app.MountKVStores(KVStoreKeys)
	app.MountTransientStores(app.GetTransientStoreKey())
	app.MountMemoryStores(app.GetMemoryStoreKey())

	// initialize BaseApp
	app.SetInitChainer(app.InitChainer)
	// SDK 0.50 runs x/upgrade in PreBlock, not BeginBlock. Without this,
	// in-place upgrades never execute the handler and later BeginBlockers
	// (e.g. IBC v8 client params) panic on unmigrated state.
	app.SetPreBlocker(app.PreBlocker)
	app.SetBeginBlocker(app.BeginBlocker)

	maxGasWanted := cast.ToUint64(appOpts.Get(flags.EVMMaxTxGasWanted))
	anteHandler, err := ante.NewAnteHandler(ante.HandlerOptions{
		AccountKeeper:          &app.AccountKeeper,
		BankKeeper:             app.BankKeeper,
		IBCKeeper:              app.IBCKeeper,
		FeeMarketKeeper:        app.FeeMarketKeeper,
		EvmKeeper:              app.EvmKeeper,
		FeegrantKeeper:         app.FeeGrantKeeper,
		SignModeHandler:        encodingConfig.TxConfig.SignModeHandler(),
		MaxTxGasWanted:         maxGasWanted,
		ExtensionOptionChecker: ante.AllowedExtensionOption,
		RollappKeeper:          *app.RollappKeeper,
		LightClientKeeper:      &app.LightClientKeeper,
		DaoKeeper:              app.DaoKeeper,
		StakingKeeper:          app.StakingKeeper,
		KycKeeper:              app.KycKeeper,
		WasmViewKeeper:         app.WasmKeeper,
	})
	if err != nil {
		panic(err)
	}
	postHandler, err := posthandler.NewPostHandler(
		posthandler.HandlerOptions{},
	)
	if err != nil {
		panic(fmt.Errorf("failed to create PostHandler: %w", err))
	}

	app.SetAnteHandler(anteHandler)
	app.SetEndBlocker(app.EndBlocker)
	app.SetPostHandler(postHandler)
	app.setupUpgradeHandlers()

	autocliv1.RegisterQueryServer(app.GRPCQueryRouter(), runtimeservices.NewAutoCLIQueryService(app.mm.Modules))

	reflectionSvc, err := runtimeservices.NewReflectionService()
	if err != nil {
		panic(err)
	}
	reflectionv1.RegisterReflectionServiceServer(app.GRPCQueryRouter(), reflectionSvc)

	// Register before serving ABCI, even on RPC-only nodes where Ethermint
	// skips RegisterNodeService. No new stores or consensus hooks are needed.
	app.retention = pruning.New(db, app.CommitMultiStore(), KVStoreKeys, cast.ToString(appOpts.Get("moniker")),
		cast.ToDuration(appOpts.Get(pruning.FlagCacheTTL)), logger)
	node.RegisterQueryServer(app.GRPCQueryRouter(), app.retention)

	if loadLatest {
		if err := app.LoadLatestVersion(); err != nil {
			cometbftos.Exit(err.Error())
		}
		if cast.ToBool(appOpts.Get("instrumentation.prometheus")) || cast.ToBool(appOpts.Get("telemetry.enabled")) {
			if err := prometheus.Register(app.retention); err != nil {
				logger.Error("failed to register retention metrics", "error", err)
			} else {
				app.metricsRegistry = prometheus.DefaultRegisterer
			}
		}
	}
	return app
}

// Name returns the name of the App
func (app *App) Name() string { return app.BaseApp.Name() }

// GetBaseApp returns the base app of the application
func (app App) GetBaseApp() *baseapp.BaseApp { return app.BaseApp }

// ModuleManager returns the app module manager. Used by upgrade tests.
func (app *App) ModuleManager() *module.Manager { return app.mm }

// Configurator returns the app module configurator. Used by upgrade tests.
func (app *App) Configurator() module.Configurator { return app.configurator }

// PreBlocker runs before BeginBlocker. Required so x/upgrade handlers execute
// at the upgrade height (SDK 0.50 moved them out of BeginBlock).
func (app *App) PreBlocker(ctx sdk.Context, _ *abci.RequestFinalizeBlock) (*sdk.ResponsePreBlock, error) {
	return app.mm.PreBlock(ctx)
}

// BeginBlocker application updates every begin block
func (app *App) BeginBlocker(ctx sdk.Context) (sdk.BeginBlock, error) {
	return app.mm.BeginBlock(ctx)
}

// EndBlocker application updates every end block
func (app *App) EndBlocker(ctx sdk.Context) (sdk.EndBlock, error) {
	return app.mm.EndBlock(ctx)
}

// InitChainer application update at chain initialization
func (app *App) InitChainer(ctx sdk.Context, req *abci.RequestInitChain) (*abci.ResponseInitChain, error) {
	metypes.SetChainId(ctx.ChainID())
	var genesisState GenesisState
	if err := cometbftjson.Unmarshal(req.AppStateBytes, &genesisState); err != nil {
		panic(err)
	}
	// The SDK manager skips absent modules. Never restore with implicit zero issuance history.
	if genesisState[minttypes.ModuleName] == nil {
		return nil, fmt.Errorf("missing mint genesis: issuance history is required")
	}
	app.UpgradeKeeper.SetModuleVersionMap(ctx, app.mm.GetVersionMap())
	return app.mm.InitGenesis(ctx, app.appCodec, genesisState)
}

// LoadHeight loads a particular height
func (app *App) LoadHeight(height int64) error {
	return app.LoadVersion(height)
}

// LegacyAmino returns SimApp's amino codec.
//
// NOTE: This is solely to be used for testing purposes as it may be desirable
// for modules to register their own custom testing types.
func (app *App) LegacyAmino() *codec.LegacyAmino {
	return app.cdc
}

// AppCodec returns an app codec.
//
// NOTE: This is solely to be used for testing purposes as it may be desirable
// for modules to register their own custom testing types.
func (app *App) AppCodec() codec.Codec {
	return app.appCodec
}

// InterfaceRegistry returns an InterfaceRegistry
func (app *App) InterfaceRegistry() types.InterfaceRegistry {
	return app.interfaceRegistry
}

// AutoCliOpts returns options for AutoCLI, used to generate query/tx commands
// that SDK 0.50 modules no longer register via GetQueryCmd.
func (app *App) AutoCliOpts() autocli.AppOptions {
	modules := make(map[string]appmodule.AppModule)
	for name, m := range app.mm.Modules {
		if appModule, ok := m.(appmodule.AppModule); ok {
			modules[name] = appModule
		}
	}

	return autocli.AppOptions{
		Modules:               modules,
		ModuleOptions:         runtimeservices.ExtractAutoCLIOptions(app.mm.Modules),
		AddressCodec:          authcodec.NewBech32Codec(sdk.GetConfig().GetBech32AccountAddrPrefix()),
		ValidatorAddressCodec: authcodec.NewBech32Codec(sdk.GetConfig().GetBech32ValidatorAddrPrefix()),
		ConsensusAddressCodec: authcodec.NewBech32Codec(sdk.GetConfig().GetBech32ConsensusAddrPrefix()),
	}
}

// RegisterAPIRoutes registers all application module routes with the provided
// API server.
func (app *App) RegisterAPIRoutes(apiSvr *api.Server, apiConfig config.APIConfig) {
	clientCtx := apiSvr.ClientCtx

	// Register new tx routes from grpc-gateway.
	authtx.RegisterGRPCGatewayRoutes(clientCtx, apiSvr.GRPCGatewayRouter)
	// Register new tendermint queries routes from grpc-gateway.
	tmservice.RegisterGRPCGatewayRoutes(clientCtx, apiSvr.GRPCGatewayRouter)

	// Register node gRPC service for grpc-gateway.
	nodeservice.RegisterGRPCGatewayRoutes(clientCtx, apiSvr.GRPCGatewayRouter)
	if err := node.RegisterQueryHandlerClient(context.Background(), apiSvr.GRPCGatewayRouter, node.NewQueryClient(clientCtx)); err != nil {
		panic(err)
	}

	// Register grpc-gateway routes for all modules.
	app.BasicModuleManager.RegisterGRPCGatewayRoutes(clientCtx, apiSvr.GRPCGatewayRouter)

	// register swagger API from root so that other applications can override easily
	if apiConfig.Swagger {
		// RegisterSwaggerAPI(clientCtx, apiSvr.Router)
		docs.RegisterOpenAPIService(appparams.Name, apiSvr.Router)
	}
	HealthcheckRegister(clientCtx, apiSvr.Router)
}

// RegisterTxService implements the Application.RegisterTxService method.
func (app *App) RegisterTxService(clientCtx client.Context) {
	authtx.RegisterTxService(app.BaseApp.GRPCQueryRouter(), clientCtx, app.BaseApp.Simulate, app.interfaceRegistry)
}

// RegisterTendermintService implements the Application.RegisterTendermintService method.
func (app *App) RegisterTendermintService(clientCtx client.Context) {
	tmservice.RegisterTendermintService(
		clientCtx,
		app.BaseApp.GRPCQueryRouter(),
		app.interfaceRegistry,
		app.Query,
	)
}

func (app *App) RegisterNodeService(clientCtx client.Context, cfg config.Config) {
	nodeservice.RegisterServiceServer(app.GRPCQueryRouter(), nodeService{
		ServiceServer: nodeservice.NewQueryServer(clientCtx, cfg),
		retention:     app.retention,
	})
}

// RegisterSwaggerAPI registers swagger route with API Server
func RegisterSwaggerAPI(_ client.Context, rtr *mux.Router) {
	staticFS, err := fs.Sub(docs.Docs, "static")
	if err != nil {
		panic(err)
	}

	staticServer := http.FileServer(http.FS(staticFS))
	rtr.PathPrefix("/static/").Handler(http.StripPrefix("/static/", staticServer))
}

// SimulationManager implements the SimulationApp interface
func (app *App) SimulationManager() *module.SimulationManager {
	return nil
}

// GetTxConfig implements ibctesting.TestingApp
func (app *App) GetTxConfig() client.TxConfig {
	return app.txConfig
}

func (app *App) ExportState(ctx sdk.Context) map[string]json.RawMessage {
	state, err := app.mm.ExportGenesis(ctx, app.AppCodec())
	if err != nil {
		panic(err)
	}
	return state
}

func (app *App) setupUpgradeHandlers() {
	for _, u := range Upgrades {
		app.setupUpgradeHandler(u)
	}
}

func (app *App) setupUpgradeHandler(upgrade upgrades.Upgrade) {
	handler := upgrade.CreateHandler(
		app.mm,
		app.configurator,
		&upgrades.UpgradeKeepers{
			WNFTKeeper:        app.WNFTKeeper,
			AccountKeeper:     &app.AccountKeeper,
			GovKeeper:         app.GovKeeper,
			RollappKeeper:     app.RollappKeeper,
			SequencerKeeper:   app.SequencerKeeper,
			ParamsKeeper:      &app.ParamsKeeper,
			DelayedAckKeeper:  &app.DelayedAckKeeper,
			EIBCKeeper:        &app.EIBCKeeper,
			LightClientKeeper: &app.LightClientKeeper,
			IBCKeeper:         app.IBCKeeper,
			MintKeeper:        &app.MintKeeper,
			SlashingKeeper:    &app.SlashingKeeper,
			ConsensusKeeper:   &app.ConsensusParamsKeeper,
			StakingKeeper:     app.StakingKeeper,
		},
	)

	app.UpgradeKeeper.SetUpgradeHandler(
		upgrade.Name,
		handler,
	)

	upgradeInfo, err := app.UpgradeKeeper.ReadUpgradeInfoFromDisk()
	if err != nil {
		panic(fmt.Errorf("failed to read upgrade info from disk: %w", err))
	}

	if upgradeInfo.Name == upgrade.Name && !app.UpgradeKeeper.IsSkipHeight(upgradeInfo.Height) {
		loader := upgradetypes.UpgradeStoreLoader(upgradeInfo.Height, &upgrade.StoreUpgrades)
		if upgrade.NewStoreLoader != nil {
			loader = upgrade.NewStoreLoader(upgradeInfo.Height)
		}
		app.SetStoreLoader(loader)
	}
}

// RegisterServices registers all module services
func (app *App) RegisterServices(cfg module.Configurator) {
	app.mm.RegisterServices(cfg)
	gravitytypes.RegisterQueryServer(cfg.QueryServer(), app.GravityRouterKeeper)
	gravitytypes.RegisterMsgServer(cfg.MsgServer(), gravitykeeper.NewMsgServerRouterImpl(app.GravityRouterKeeper))
}
