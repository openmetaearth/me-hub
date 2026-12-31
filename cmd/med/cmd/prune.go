package cmd

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	dbm "github.com/cometbft/cometbft-db"
	"github.com/cometbft/cometbft/libs/log"
	cmtstate "github.com/cometbft/cometbft/state"
	cmtstore "github.com/cometbft/cometbft/store"
	"github.com/cosmos/cosmos-sdk/client/flags"
	sdkserver "github.com/cosmos/cosmos-sdk/server"
	servertypes "github.com/cosmos/cosmos-sdk/server/types"
	pruningtypes "github.com/cosmos/cosmos-sdk/store/pruning/types"
	"github.com/cosmos/cosmos-sdk/store/rootmulti"
	"github.com/dustin/go-humanize"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/openmetaearth/me-hub/app/keepers"
)

const (
	flagPruneAppDBBackend = "app-db-backend"
	flagPruneDBBackend    = "db-backend"
	flagPruneBatchSize    = "batch-size"
	flagPruneFromHeight   = "from-height"
	flagPruneCompactEvery = "compact-every"
	flagPruneSkipCompact  = "skip-compact"
	flagPruneCompactOnly  = "compact-only"
	flagPruneDBTarget     = "db"
	flagPruneKeepBlocks   = "keep-blocks"
	flagPruneDetail       = "detail"

	defaultPruneBatchSize  int64 = 2000
	defaultPruneKeepBlocks int64 = 1000
)

var (
	pruneHeightsKey = []byte("s/pruneheights")

	knownAppDBs   = []string{"application", "evmindexer"}
	knownCometDBs = []string{"blockstore", "state", "tx_index"}
)

// PruneCmd returns the offline database pruning and compaction command tree.
// Always stop the node before running any offline prune/compact operation.
func PruneCmd(appCreator servertypes.AppCreator, defaultNodeHome string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "prune [pruning-method]",
		Short: "Prune and compact node databases offline (stop med first)",
		Long: `Prune application IAVL history states offline in batches and compact the underlying DB to reclaim disk space.

IMPORTANT: Stop the running med process before executing this command.

Pruning methods:
  default:    keep the last 362880 states
  nothing:    no-op (keep all historic states)
  everything: keep the 2 latest states
  custom:     keep '--pruning-keep-recent' recent states

Subcommands:
  med prune status    Inspect offline DB sizes and retained height ranges
  med prune compact   Compact node databases without deleting versions
  med prune cometbft  Prune and compact CometBFT blockstore.db and state.db`,
		Example: strings.Join([]string{
			"  med prune everything --home ~/.mechain --batch-size 2000",
			"  med prune custom --pruning-keep-recent 100 --batch-size 2000 --compact-every 50",
			"  med prune everything --from-height 3500000 --batch-size 2000",
			"  med prune --compact-only --db all --home ~/.mechain",
			"  med prune cometbft --keep-blocks 1000 --home ~/.mechain",
			"  med prune status --detail --home ~/.mechain",
		}, "\n"),
		Args: cobra.RangeArgs(0, 1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPruneApplication(cmd, args, appCreator, defaultNodeHome)
		},
	}

	cmd.Flags().String(flags.FlagHome, defaultNodeHome, "The application home directory")
	cmd.Flags().String(flagPruneAppDBBackend, "", "Backend type for application/evmindexer DB (default from app.toml/config.toml or goleveldb)")
	cmd.Flags().String(flagPruneDBBackend, "", "Backend type for CometBFT DBs when used with --compact-only (default from config.toml or goleveldb)")
	cmd.Flags().String(sdkserver.FlagPruning, "", "Pruning strategy (default|nothing|everything|custom); overridden by positional argument")
	cmd.Flags().Uint64(sdkserver.FlagPruningKeepRecent, 0, "Number of recent heights to keep on disk (used when pruning is 'custom')")
	cmd.Flags().Uint64(sdkserver.FlagPruningInterval, 10, "Pruning interval kept for compatibility with pruning options validation")
	cmd.Flags().Int64(flagPruneBatchSize, defaultPruneBatchSize, "Number of heights to delete per IAVL commit batch (prevents OOM on large DBs)")
	cmd.Flags().Int64(flagPruneFromHeight, 0, "Starting height to prune from (0 auto-detects the earliest existing IAVL version)")
	cmd.Flags().Int64(flagPruneCompactEvery, 0, "Run DB compaction every N batches (0 compacts once at the end)")
	cmd.Flags().Bool(flagPruneSkipCompact, false, "Skip DB compaction after pruning")
	cmd.Flags().Bool(flagPruneCompactOnly, false, "Skip IAVL version deletion and only compact the DB specified by --db")
	cmd.Flags().String(flagPruneDBTarget, "application", "Target DB for --compact-only: application|blockstore|state|tx_index|evmindexer|all")

	cmd.AddCommand(
		pruneStatusCmd(defaultNodeHome),
		pruneCompactCmd(defaultNodeHome),
		pruneCometBFTCmd(defaultNodeHome),
	)

	return cmd
}

func pruneStatusCmd(defaultNodeHome string) *cobra.Command {
	var detail bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Inspect offline DB disk sizes and retained height ranges",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runPruneStatus(cmd, defaultNodeHome, detail)
		},
	}

	cmd.Flags().String(flags.FlagHome, defaultNodeHome, "The application home directory")
	cmd.Flags().String(flagPruneAppDBBackend, "", "Backend type for application DB (default from app.toml/config.toml or goleveldb)")
	cmd.Flags().String(flagPruneDBBackend, "", "Backend type for CometBFT DBs (default from config.toml or goleveldb)")
	cmd.Flags().BoolVar(&detail, flagPruneDetail, false, "Include per-store earliest IAVL height")

	return cmd
}

func pruneCompactCmd(defaultNodeHome string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "compact",
		Short: "Compact node databases offline to reclaim disk space",
		Long: `Compact one or more databases under <home>/data using the backend's native Compaction.

Supported --db targets:
  application, blockstore, state, tx_index, evmindexer, all`,
		Example: "  med prune compact --db all --home ~/.mechain",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			home, appBackend, cometBackend := resolvePruneEnv(cmd, defaultNodeHome)
			dbTarget, _ := cmd.Flags().GetString(flagPruneDBTarget)
			return compactDatabases(cmd, home, dbTarget, appBackend, cometBackend)
		},
	}

	cmd.Flags().String(flags.FlagHome, defaultNodeHome, "The application home directory")
	cmd.Flags().String(flagPruneDBTarget, "application", "Target DB to compact: application|blockstore|state|tx_index|evmindexer|all")
	cmd.Flags().String(flagPruneAppDBBackend, "", "Backend type for application/evmindexer DB (default from app.toml/config.toml or goleveldb)")
	cmd.Flags().String(flagPruneDBBackend, "", "Backend type for CometBFT DBs (default from config.toml or goleveldb)")

	return cmd
}

func pruneCometBFTCmd(defaultNodeHome string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cometbft",
		Short: "Prune and compact CometBFT blockstore.db and state.db offline",
		Long: `Prune historical blocks from blockstore.db and historical consensus states from state.db,
keeping the most recent '--keep-blocks' heights, then compact both databases.`,
		Example: "  med prune cometbft --keep-blocks 1000 --home ~/.mechain",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runPruneCometBFT(cmd, defaultNodeHome)
		},
	}

	cmd.Flags().String(flags.FlagHome, defaultNodeHome, "The application home directory")
	cmd.Flags().Int64(flagPruneKeepBlocks, defaultPruneKeepBlocks, "Number of recent blocks and CometBFT states to keep (must be >= 1)")
	cmd.Flags().String(flagPruneDBBackend, "", "Backend type for CometBFT DBs (default from config.toml or goleveldb)")
	cmd.Flags().Bool(flagPruneSkipCompact, false, "Skip DB compaction after pruning")

	return cmd
}

func resolvePruneEnv(cmd *cobra.Command, defaultNodeHome string) (home string, appBackend, cometBackend dbm.BackendType) {
	serverCtx := sdkserver.GetServerContextFromCmd(cmd)

	homeFlag, _ := cmd.Flags().GetString(flags.FlagHome)
	home = firstNonEmpty(homeFlag, serverCtxRootDir(serverCtx), defaultNodeHome)

	cometStr := firstNonEmpty(
		changedStringFlag(cmd, flagPruneDBBackend),
		serverCtxDBBackend(serverCtx),
		serverCtxViperString(serverCtx, "db_backend"),
		string(dbm.GoLevelDBBackend),
	)
	appStr := firstNonEmpty(
		changedStringFlag(cmd, flagPruneAppDBBackend),
		serverCtxViperString(serverCtx, flagPruneAppDBBackend),
		cometStr,
	)

	return home, dbm.BackendType(appStr), dbm.BackendType(cometStr)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func changedStringFlag(cmd *cobra.Command, name string) string {
	if flag := cmd.Flags().Lookup(name); flag != nil && flag.Changed {
		v, _ := cmd.Flags().GetString(name)
		return v
	}
	return ""
}

func serverCtxRootDir(ctx *sdkserver.Context) string {
	if ctx != nil && ctx.Config != nil {
		return ctx.Config.RootDir
	}
	return ""
}

func serverCtxDBBackend(ctx *sdkserver.Context) string {
	if ctx != nil && ctx.Config != nil {
		return ctx.Config.DBBackend
	}
	return ""
}

func serverCtxViperString(ctx *sdkserver.Context, key string) string {
	if ctx != nil && ctx.Viper != nil {
		return ctx.Viper.GetString(key)
	}
	return ""
}

func buildPruneAppOpts(cmd *cobra.Command, home string, appBackend, cometBackend dbm.BackendType, opts pruningtypes.PruningOptions) *viper.Viper {
	vp := viper.New()
	if serverCtx := sdkserver.GetServerContextFromCmd(cmd); serverCtx != nil && serverCtx.Viper != nil {
		for _, k := range serverCtx.Viper.AllKeys() {
			vp.Set(k, serverCtx.Viper.Get(k))
		}
	}

	vp.Set(flags.FlagHome, home)
	vp.Set(flagPruneAppDBBackend, string(appBackend))
	vp.Set("db_backend", string(cometBackend))
	vp.Set(sdkserver.FlagPruning, strategyName(opts))
	vp.Set(sdkserver.FlagPruningKeepRecent, opts.KeepRecent)
	if opts.Interval > 0 {
		vp.Set(sdkserver.FlagPruningInterval, opts.Interval)
	} else {
		vp.Set(sdkserver.FlagPruningInterval, uint64(10))
	}
	// Avoid loading millions of IAVL roots into memory during offline pruning.
	vp.Set(sdkserver.FlagIAVLLazyLoading, true)
	vp.Set(sdkserver.FlagStateSyncSnapshotInterval, uint64(0))
	return vp
}

func strategyName(opts pruningtypes.PruningOptions) string {
	switch opts.GetPruningStrategy() {
	case pruningtypes.PruningDefault:
		return pruningtypes.PruningOptionDefault
	case pruningtypes.PruningNothing:
		return pruningtypes.PruningOptionNothing
	case pruningtypes.PruningEverything:
		return pruningtypes.PruningOptionEverything
	case pruningtypes.PruningCustom:
		return pruningtypes.PruningOptionCustom
	default:
		return pruningtypes.PruningOptionDefault
	}
}

func resolvePruningOptions(cmd *cobra.Command, args []string) (pruningtypes.PruningOptions, error) {
	vp := viper.New()

	var strategy string
	switch {
	case len(args) > 0:
		strategy = args[0]
	case cmd.Flags().Changed(sdkserver.FlagPruning):
		strategy, _ = cmd.Flags().GetString(sdkserver.FlagPruning)
	default:
		strategy = pruningtypes.PruningOptionDefault
	}
	vp.Set(sdkserver.FlagPruning, strategy)

	keepRecent, _ := cmd.Flags().GetUint64(sdkserver.FlagPruningKeepRecent)
	interval, _ := cmd.Flags().GetUint64(sdkserver.FlagPruningInterval)
	if interval == 0 {
		interval = 10
	}
	vp.Set(sdkserver.FlagPruningKeepRecent, keepRecent)
	vp.Set(sdkserver.FlagPruningInterval, interval)

	return sdkserver.GetPruningOptionsFromFlags(vp)
}

type appPruneConfig struct {
	batchSize    int64
	fromHeight   int64
	compactEvery int64
	skipCompact  bool
	pruningOpts  pruningtypes.PruningOptions
}

func parseAppPruneConfig(cmd *cobra.Command, args []string) (appPruneConfig, error) {
	batchSize, _ := cmd.Flags().GetInt64(flagPruneBatchSize)
	if batchSize <= 0 {
		return appPruneConfig{}, fmt.Errorf("--%s must be greater than 0, got %d", flagPruneBatchSize, batchSize)
	}
	fromHeight, _ := cmd.Flags().GetInt64(flagPruneFromHeight)
	if fromHeight < 0 {
		return appPruneConfig{}, fmt.Errorf("--%s must be >= 0, got %d", flagPruneFromHeight, fromHeight)
	}
	compactEvery, _ := cmd.Flags().GetInt64(flagPruneCompactEvery)
	if compactEvery < 0 {
		return appPruneConfig{}, fmt.Errorf("--%s must be >= 0, got %d", flagPruneCompactEvery, compactEvery)
	}
	skipCompact, _ := cmd.Flags().GetBool(flagPruneSkipCompact)

	pruningOpts, err := resolvePruningOptions(cmd, args)
	if err != nil {
		return appPruneConfig{}, err
	}

	return appPruneConfig{
		batchSize:    batchSize,
		fromHeight:   fromHeight,
		compactEvery: compactEvery,
		skipCompact:  skipCompact,
		pruningOpts:  pruningOpts,
	}, nil
}

func resolvePruneStartHeight(cmd *cobra.Command, db dbm.DB, rootMultiStore *rootmulti.Store, fromHeight int64) (int64, error) {
	if fromHeight > 0 {
		return fromHeight, nil
	}
	earliest, err := findEarliestIAVLVersion(db, sortedStoreNames(rootMultiStore))
	if err != nil {
		return 0, fmt.Errorf("failed to detect earliest IAVL version: %w", err)
	}
	if earliest > 0 {
		cmd.Printf("auto-detected earliest IAVL height: %d\n", earliest)
	}
	return earliest, nil
}

func compactDBWithLog(cmd *cobra.Command, db dbm.DB, name string) error {
	cmd.Printf("compacting %s.db (this may take a while)...\n", name)
	start := time.Now()
	if err := db.Compact(nil, nil); err != nil {
		return fmt.Errorf("failed to compact %s.db: %w", name, err)
	}
	cmd.Printf("%s.db compacted in %s\n", name, time.Since(start).Round(time.Millisecond))
	return nil
}

func runPruneApplication(cmd *cobra.Command, args []string, appCreator servertypes.AppCreator, defaultNodeHome string) error {
	home, appBackend, cometBackend := resolvePruneEnv(cmd, defaultNodeHome)

	if compactOnly, _ := cmd.Flags().GetBool(flagPruneCompactOnly); compactOnly {
		dbTarget, _ := cmd.Flags().GetString(flagPruneDBTarget)
		return compactDatabases(cmd, home, dbTarget, appBackend, cometBackend)
	}

	cfg, err := parseAppPruneConfig(cmd, args)
	if err != nil {
		return err
	}
	if cfg.pruningOpts.GetPruningStrategy() == pruningtypes.PruningNothing {
		cmd.Println("pruning strategy is 'nothing', nothing to delete")
		return nil
	}

	dataDir := filepath.Join(home, "data")
	appDBPath := filepath.Join(dataDir, "application.db")
	if _, err := os.Stat(appDBPath); err != nil {
		return fmt.Errorf("application.db not found at %s: %w", appDBPath, err)
	}

	sizeBefore, _ := getDirSize(appDBPath)
	cmd.Printf("opening application.db (%s, backend=%s, size=%s)\n", appDBPath, appBackend, humanizeSize(sizeBefore))

	db, closeDB, err := openManagedDB("application", appBackend, dataDir)
	if err != nil {
		return err
	}
	defer func() { _ = closeDB() }()

	latestHeight := rootmulti.GetLatestVersion(db)
	if latestHeight <= 0 {
		return fmt.Errorf("the database has no valid heights to prune, latest height: %d", latestHeight)
	}

	pruneEnd := latestHeight - int64(cfg.pruningOpts.KeepRecent)
	cmd.Printf("pruning options: strategy=%s, keep-recent=%d, latest-height=%d, prune-below=%d, batch-size=%d\n",
		strategyName(cfg.pruningOpts), cfg.pruningOpts.KeepRecent, latestHeight, pruneEnd, cfg.batchSize)

	if pruneEnd <= 1 {
		cmd.Println("no heights to prune")
		return nil
	}

	logger := log.NewTMLogger(log.NewSyncWriter(cmd.OutOrStdout()))
	appOpts := buildPruneAppOpts(cmd, home, appBackend, cometBackend, cfg.pruningOpts)
	rootMultiStore, ok := appCreator(logger, db, nil, appOpts).CommitMultiStore().(*rootmulti.Store)
	if !ok {
		return errors.New("currently only supports pruning of rootmulti.Store")
	}

	prunedBatches, err := executeAppPruning(cmd, db, rootMultiStore, pruneEnd, cfg, appDBPath)
	if err != nil {
		return err
	}

	if err := closeDB(); err != nil {
		return fmt.Errorf("failed to close application.db: %w", err)
	}

	sizeAfter, _ := getDirSize(appDBPath)
	cmd.Printf("done: batches=%d, application.db size %s -> %s\n",
		prunedBatches, humanizeSize(sizeBefore), humanizeSize(sizeAfter))
	return nil
}

func executeAppPruning(
	cmd *cobra.Command,
	db dbm.DB,
	rootMultiStore *rootmulti.Store,
	pruneEnd int64,
	cfg appPruneConfig,
	appDBPath string,
) (int64, error) {
	startHeight, err := resolvePruneStartHeight(cmd, db, rootMultiStore, cfg.fromHeight)
	if err != nil {
		return 0, err
	}
	if startHeight <= 0 {
		cmd.Println("no IAVL versions found to prune")
		return 0, nil
	}

	prunedBatches, compactedAtEnd, err := pruneRootMultiStoreBatched(
		cmd, db, rootMultiStore, startHeight, pruneEnd, cfg.batchSize, cfg.compactEvery, cfg.skipCompact, appDBPath,
	)
	if err != nil {
		return 0, err
	}

	if err := cleanStalePruneHeights(db, pruneEnd); err != nil {
		return 0, fmt.Errorf("failed to clean stale s/pruneheights metadata: %w", err)
	}

	if !cfg.skipCompact && !compactedAtEnd {
		if err := compactDBWithLog(cmd, db, "application"); err != nil {
			return 0, err
		}
	}

	return prunedBatches, nil
}

func openManagedDB(name string, backend dbm.BackendType, dataDir string) (dbm.DB, func() error, error) {
	db, err := dbm.NewDB(name, backend, dataDir)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to open %s.db: %w", name, err)
	}
	closed := false
	closeFn := func() error {
		if closed {
			return nil
		}
		closed = true
		return db.Close()
	}
	return db, closeFn, nil
}

func pruneRootMultiStoreBatched(
	cmd *cobra.Command,
	db dbm.DB,
	rootMultiStore *rootmulti.Store,
	startHeight, pruneEnd, batchSize, compactEvery int64,
	skipCompact bool,
	appDBPath string,
) (batches int64, compactedOnLastBatch bool, err error) {
	if startHeight >= pruneEnd {
		cmd.Printf("no heights to prune (start=%d >= prune-below=%d)\n", startHeight, pruneEnd)
		return 0, false, nil
	}

	totalHeights := pruneEnd - startHeight
	totalStart := time.Now()
	heightsBuf := make([]int64, 0, minInt64(batchSize, totalHeights))

	for cur := startHeight; cur < pruneEnd; cur += batchSize {
		end := cur + batchSize
		if end > pruneEnd {
			end = pruneEnd
		}

		heightsBuf = heightsBuf[:0]
		for h := cur; h < end; h++ {
			heightsBuf = append(heightsBuf, h)
		}

		batchStart := time.Now()
		if err := rootMultiStore.PruneStores(false, heightsBuf); err != nil {
			return batches, false, fmt.Errorf("failed to prune heights [%d, %d): %w", cur, end, err)
		}

		batches++
		compactedOnLastBatch = false
		done := end - startHeight
		pct := float64(done) * 100.0 / float64(totalHeights)
		cmd.Printf("batch #%d: pruned [%d, %d] (%d/%d, %.2f%%) in %s (elapsed %s)\n",
			batches, cur, end-1, done, totalHeights, pct,
			time.Since(batchStart).Round(time.Millisecond),
			time.Since(totalStart).Round(time.Second),
		)

		if compactEvery > 0 && !skipCompact && batches%compactEvery == 0 {
			cmd.Printf("running periodic compaction after batch #%d...\n", batches)
			cStart := time.Now()
			if err := db.Compact(nil, nil); err != nil {
				return batches, false, fmt.Errorf("periodic compaction failed after batch #%d: %w", batches, err)
			}
			curSize, _ := getDirSize(appDBPath)
			cmd.Printf("periodic compaction done in %s (application.db size=%s)\n",
				time.Since(cStart).Round(time.Millisecond),
				humanizeSize(curSize),
			)
			compactedOnLastBatch = true
		}
	}

	return batches, compactedOnLastBatch, nil
}

func runPruneCometBFT(cmd *cobra.Command, defaultNodeHome string) error {
	home, _, cometBackend := resolvePruneEnv(cmd, defaultNodeHome)

	keepBlocks, _ := cmd.Flags().GetInt64(flagPruneKeepBlocks)
	if keepBlocks < 1 {
		return fmt.Errorf("--%s must be >= 1, got %d", flagPruneKeepBlocks, keepBlocks)
	}
	skipCompact, _ := cmd.Flags().GetBool(flagPruneSkipCompact)

	dataDir := filepath.Join(home, "data")
	bsPath := filepath.Join(dataDir, "blockstore.db")
	stPath := filepath.Join(dataDir, "state.db")
	if err := requirePathsExist(bsPath, stPath); err != nil {
		return err
	}

	bsSizeBefore, _ := getDirSize(bsPath)
	stSizeBefore, _ := getDirSize(stPath)

	bsDB, closeBS, err := openManagedDB("blockstore", cometBackend, dataDir)
	if err != nil {
		return err
	}
	defer func() { _ = closeBS() }()

	stDB, closeST, err := openManagedDB("state", cometBackend, dataDir)
	if err != nil {
		return err
	}
	defer func() { _ = closeST() }()

	if err := pruneCometBFTData(cmd, bsDB, stDB, keepBlocks); err != nil {
		return err
	}

	if !skipCompact {
		if err := compactDBWithLog(cmd, bsDB, "blockstore"); err != nil {
			return err
		}
		if err := compactDBWithLog(cmd, stDB, "state"); err != nil {
			return err
		}
	}

	if err := closeBS(); err != nil {
		return fmt.Errorf("failed to close blockstore.db: %w", err)
	}
	if err := closeST(); err != nil {
		return fmt.Errorf("failed to close state.db: %w", err)
	}

	bsSizeAfter, _ := getDirSize(bsPath)
	stSizeAfter, _ := getDirSize(stPath)
	cmd.Printf("done: blockstore.db %s -> %s, state.db %s -> %s\n",
		humanizeSize(bsSizeBefore), humanizeSize(bsSizeAfter),
		humanizeSize(stSizeBefore), humanizeSize(stSizeAfter),
	)
	return nil
}

func requirePathsExist(paths ...string) error {
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("%s not found at %s: %w", filepath.Base(p), p, err)
		}
	}
	return nil
}

func pruneCometBFTData(cmd *cobra.Command, bsDB, stDB dbm.DB, keepBlocks int64) error {
	blockStore := cmtstore.NewBlockStore(bsDB)
	stateStore := cmtstate.NewStore(stDB, cmtstate.StoreOptions{})

	base := blockStore.Base()
	bsHeight := blockStore.Height()
	loadedState, err := stateStore.Load()
	if err != nil {
		return fmt.Errorf("failed to load CometBFT state: %w", err)
	}
	if loadedState.IsEmpty() {
		return errors.New("CometBFT state.db is empty")
	}

	latest := minInt64(bsHeight, loadedState.LastBlockHeight)
	retainHeight := latest - keepBlocks + 1
	cmd.Printf("CometBFT heights: base=%d, blockstore=%d, state=%d, keep-blocks=%d, retain-height=%d\n",
		base, bsHeight, loadedState.LastBlockHeight, keepBlocks, retainHeight)

	if base <= 0 || retainHeight <= base {
		cmd.Println("no CometBFT blocks/states to prune")
		return nil
	}

	pStart := time.Now()
	pruned, err := blockStore.PruneBlocks(retainHeight)
	if err != nil {
		return fmt.Errorf("failed to prune blockstore.db: %w", err)
	}
	cmd.Printf("pruned %d blocks from blockstore.db (new base=%d) in %s\n",
		pruned, blockStore.Base(), time.Since(pStart).Round(time.Millisecond))

	sStart := time.Now()
	if err := stateStore.PruneStates(base, retainHeight); err != nil {
		return fmt.Errorf("failed to prune state.db: %w", err)
	}
	cmd.Printf("pruned states [%d, %d) from state.db in %s\n",
		base, retainHeight, time.Since(sStart).Round(time.Millisecond))
	return nil
}

func compactDatabases(cmd *cobra.Command, home, target string, appBackend, cometBackend dbm.BackendType) error {
	dataDir := filepath.Join(home, "data")
	target = strings.ToLower(strings.TrimSpace(target))

	type dbSpec struct {
		name    string
		backend dbm.BackendType
		require bool
	}

	var specs []dbSpec
	switch target {
	case "", "application":
		specs = []dbSpec{{name: "application", backend: appBackend, require: true}}
	case "evmindexer":
		specs = []dbSpec{{name: "evmindexer", backend: appBackend, require: true}}
	case "blockstore", "state", "tx_index":
		specs = []dbSpec{{name: target, backend: cometBackend, require: true}}
	case "all":
		for _, name := range knownAppDBs {
			specs = append(specs, dbSpec{name: name, backend: appBackend, require: false})
		}
		for _, name := range knownCometDBs {
			specs = append(specs, dbSpec{name: name, backend: cometBackend, require: false})
		}
	default:
		return fmt.Errorf("unsupported --%s target %q (expected: application|blockstore|state|tx_index|evmindexer|all)", flagPruneDBTarget, target)
	}

	compacted := 0
	for _, spec := range specs {
		dbPath := filepath.Join(dataDir, spec.name+".db")
		if _, err := os.Stat(dbPath); err != nil {
			if os.IsNotExist(err) && !spec.require {
				continue
			}
			return fmt.Errorf("%s.db not found at %s: %w", spec.name, dbPath, err)
		}

		sizeBefore, _ := getDirSize(dbPath)
		cmd.Printf("compacting %s.db (backend=%s, size=%s)...\n",
			spec.name, spec.backend, humanizeSize(sizeBefore))

		start := time.Now()
		db, err := dbm.NewDB(spec.name, spec.backend, dataDir)
		if err != nil {
			return fmt.Errorf("failed to open %s.db: %w", spec.name, err)
		}
		compactErr := db.Compact(nil, nil)
		closeErr := db.Close()
		if compactErr != nil {
			return fmt.Errorf("failed to compact %s.db: %w", spec.name, compactErr)
		}
		if closeErr != nil {
			return fmt.Errorf("failed to close %s.db: %w", spec.name, closeErr)
		}

		sizeAfter, _ := getDirSize(dbPath)
		cmd.Printf("compacted %s.db in %s: %s -> %s\n",
			spec.name,
			time.Since(start).Round(time.Millisecond),
			humanizeSize(sizeBefore),
			humanizeSize(sizeAfter),
		)
		compacted++
	}

	if compacted == 0 {
		return fmt.Errorf("no databases found in %s", dataDir)
	}
	return nil
}

func runPruneStatus(cmd *cobra.Command, defaultNodeHome string, detail bool) error {
	home, appBackend, cometBackend := resolvePruneEnv(cmd, defaultNodeHome)
	dataDir := filepath.Join(home, "data")

	cmd.Printf("Home: %s (app-db-backend=%s, db-backend=%s)\n\n", home, appBackend, cometBackend)
	if err := printDataDirUsage(cmd, dataDir); err != nil {
		return err
	}
	if err := printApplicationStatus(cmd, dataDir, appBackend, detail); err != nil {
		return err
	}
	return printCometBFTStatus(cmd, dataDir, cometBackend)
}

func printDataDirUsage(cmd *cobra.Command, dataDir string) error {
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return fmt.Errorf("failed to read data directory %s: %w", dataDir, err)
	}

	cmd.Println("Disk usage:")
	var totalBytes int64
	for _, entry := range entries {
		sz, sizeErr := dirEntrySize(filepath.Join(dataDir, entry.Name()), entry)
		if sizeErr != nil {
			cmd.Printf("  %-22s error: %v\n", entry.Name(), sizeErr)
			continue
		}
		totalBytes += sz
		cmd.Printf("  %-22s %s\n", entry.Name(), humanizeSize(sz))
	}
	cmd.Printf("  %-22s %s\n", "TOTAL", humanizeSize(totalBytes))
	return nil
}

func dirEntrySize(fullPath string, entry os.DirEntry) (int64, error) {
	if entry.IsDir() {
		return getDirSize(fullPath)
	}
	info, err := entry.Info()
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func printApplicationStatus(cmd *cobra.Command, dataDir string, appBackend dbm.BackendType, detail bool) error {
	if _, err := os.Stat(filepath.Join(dataDir, "application.db")); err != nil {
		return nil
	}

	cmd.Println("\nApplication DB (application.db):")
	db, err := dbm.NewDB("application", appBackend, dataDir)
	if err != nil {
		return fmt.Errorf("failed to open application.db: %w", err)
	}
	defer func() { _ = db.Close() }()

	latest := rootmulti.GetLatestVersion(db)
	cmd.Printf("  latest_height:   %d\n", latest)

	storeNames := make([]string, 0, len(keepers.KVStoreKeys))
	for name := range keepers.KVStoreKeys {
		storeNames = append(storeNames, name)
	}
	sort.Strings(storeNames)

	type storeRange struct {
		name     string
		earliest int64
	}
	var minEarliest int64
	ranges := make([]storeRange, 0, len(storeNames))
	for _, name := range storeNames {
		v, err := earliestIAVLVersion(db, name)
		if err != nil {
			return fmt.Errorf("failed to inspect store %s: %w", name, err)
		}
		if v <= 0 {
			continue
		}
		if minEarliest == 0 || v < minEarliest {
			minEarliest = v
		}
		ranges = append(ranges, storeRange{name: name, earliest: v})
	}

	cmd.Printf("  earliest_height: %d\n", minEarliest)
	if latest > 0 && minEarliest > 0 && latest >= minEarliest {
		cmd.Printf("  retained_span:   %d heights\n", latest-minEarliest+1)
	}
	if detail {
		cmd.Println("  stores:")
		for _, sr := range ranges {
			cmd.Printf("    %-24s earliest=%d\n", sr.name, sr.earliest)
		}
	}
	return nil
}

func printCometBFTStatus(cmd *cobra.Command, dataDir string, cometBackend dbm.BackendType) error {
	if _, err := os.Stat(filepath.Join(dataDir, "blockstore.db")); err != nil {
		return nil
	}

	cmd.Println("\nCometBFT DBs:")
	bsDB, err := dbm.NewDB("blockstore", cometBackend, dataDir)
	if err != nil {
		return fmt.Errorf("failed to open blockstore.db: %w", err)
	}
	bs := cmtstore.NewBlockStore(bsDB)
	base, height := bs.Base(), bs.Height()
	_ = bs.Close()

	cmd.Printf("  blockstore.db:   base=%d, latest=%d", base, height)
	if base > 0 && height >= base {
		cmd.Printf(" (%d blocks)\n", height-base+1)
	} else {
		cmd.Println()
	}

	if _, err := os.Stat(filepath.Join(dataDir, "state.db")); err != nil {
		return nil
	}
	stDB, err := dbm.NewDB("state", cometBackend, dataDir)
	if err != nil {
		return fmt.Errorf("failed to open state.db: %w", err)
	}
	stStore := cmtstate.NewStore(stDB, cmtstate.StoreOptions{})
	st, stErr := stStore.Load()
	_ = stStore.Close()
	if stErr != nil {
		cmd.Printf("  state.db:        error=%v\n", stErr)
	} else {
		cmd.Printf("  state.db:        last_block_height=%d\n", st.LastBlockHeight)
	}
	return nil
}

// earliestIAVLVersion seeks the first IAVL root key (prefix "s/k:<store>/r") in O(1) DB seek.
func earliestIAVLVersion(db dbm.DB, storeName string) (int64, error) {
	prefix := []byte("s/k:" + storeName + "/r")
	itr, err := dbm.IteratePrefix(db, prefix)
	if err != nil {
		return 0, err
	}
	defer itr.Close()

	if !itr.Valid() {
		return 0, itr.Error()
	}

	key := itr.Key()
	if len(key) != len(prefix)+8 {
		return 0, fmt.Errorf("unexpected IAVL root key length for store %s: %d", storeName, len(key))
	}
	return int64(binary.BigEndian.Uint64(key[len(prefix):])), itr.Error()
}

func findEarliestIAVLVersion(db dbm.DB, storeNames []string) (int64, error) {
	var minVersion int64
	for _, name := range storeNames {
		v, err := earliestIAVLVersion(db, name)
		if err != nil {
			return 0, err
		}
		if v > 0 && (minVersion == 0 || v < minVersion) {
			minVersion = v
		}
	}
	return minVersion, nil
}

func sortedStoreNames(rs *rootmulti.Store) []string {
	keysByName := rs.StoreKeysByName()
	names := make([]string, 0, len(keysByName))
	for name := range keysByName {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// cleanStalePruneHeights removes heights < pruneEnd from s/pruneheights so online pruning
// does not re-queue versions that have already been deleted offline.
func cleanStalePruneHeights(db dbm.DB, pruneEnd int64) error {
	bz, err := db.Get(pruneHeightsKey)
	if err != nil {
		return err
	}
	if len(bz) == 0 {
		return nil
	}

	var remaining []byte
	for offset := 0; offset+8 <= len(bz); offset += 8 {
		h := int64(binary.BigEndian.Uint64(bz[offset : offset+8]))
		if h >= pruneEnd {
			remaining = append(remaining, bz[offset:offset+8]...)
		}
	}

	if len(remaining) == len(bz) {
		return nil
	}
	if len(remaining) == 0 {
		return db.DeleteSync(pruneHeightsKey)
	}
	return db.SetSync(pruneHeightsKey, remaining)
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func humanizeSize(size int64) string {
	if size < 0 {
		size = 0
	}
	return humanize.Bytes(uint64(size))
}
