package cmd

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	dbm "github.com/cometbft/cometbft-db"
	"github.com/cometbft/cometbft/crypto/ed25519"
	"github.com/cometbft/cometbft/libs/log"
	cmtprotoversion "github.com/cometbft/cometbft/proto/tendermint/version"
	cmtstate "github.com/cometbft/cometbft/state"
	cmtstore "github.com/cometbft/cometbft/store"
	cmttypes "github.com/cometbft/cometbft/types"
	cmtversion "github.com/cometbft/cometbft/version"
	servertypes "github.com/cosmos/cosmos-sdk/server/types"
	"github.com/cosmos/cosmos-sdk/store/rootmulti"
	storetypes "github.com/cosmos/cosmos-sdk/store/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
	"github.com/stretchr/testify/require"
)

type stubPruneApp struct {
	servertypes.Application
	cms storetypes.CommitMultiStore
}

func (a stubPruneApp) CommitMultiStore() storetypes.CommitMultiStore {
	return a.cms
}

func setupTestAppDB(t *testing.T, home string, totalVersions int) (bankKey, stakingKey *storetypes.KVStoreKey) {
	t.Helper()

	dataDir := filepath.Join(home, "data")
	require.NoError(t, os.MkdirAll(dataDir, 0o755))

	db, err := dbm.NewDB("application", dbm.GoLevelDBBackend, dataDir)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()

	bankKey = sdk.NewKVStoreKey(banktypes.StoreKey)
	stakingKey = sdk.NewKVStoreKey(stakingtypes.StoreKey)

	rs := rootmulti.NewStore(db, log.NewNopLogger())
	rs.MountStoreWithDB(bankKey, storetypes.StoreTypeIAVL, nil)
	rs.MountStoreWithDB(stakingKey, storetypes.StoreTypeIAVL, nil)
	require.NoError(t, rs.LoadLatestVersion())

	for v := 1; v <= totalVersions; v++ {
		rs.GetKVStore(bankKey).Set([]byte("balance"), []byte(fmt.Sprintf("v%d", v)))
		rs.GetKVStore(bankKey).Set([]byte(fmt.Sprintf("tx-%d", v)), []byte("payload"))
		rs.GetKVStore(stakingKey).Set([]byte("power"), []byte(fmt.Sprintf("p%d", v)))
		rs.Commit()
	}

	return bankKey, stakingKey
}

func newStubAppCreator(bankKey, stakingKey *storetypes.KVStoreKey) servertypes.AppCreator {
	return func(logger log.Logger, db dbm.DB, _ io.Writer, _ servertypes.AppOptions) servertypes.Application {
		rs := rootmulti.NewStore(db, logger)
		rs.SetLazyLoading(true)
		rs.MountStoreWithDB(bankKey, storetypes.StoreTypeIAVL, nil)
		rs.MountStoreWithDB(stakingKey, storetypes.StoreTypeIAVL, nil)
		if err := rs.LoadLatestVersion(); err != nil {
			panic(err)
		}
		return stubPruneApp{cms: rs}
	}
}

func encodeHeights(heights ...int64) []byte {
	bz := make([]byte, 0, len(heights)*8)
	buf := make([]byte, 8)
	for _, h := range heights {
		binary.BigEndian.PutUint64(buf, uint64(h))
		bz = append(bz, buf...)
	}
	return bz
}

func setupTestCometBFTDBs(t *testing.T, home string, totalBlocks int64) {
	t.Helper()

	dataDir := filepath.Join(home, "data")
	require.NoError(t, os.MkdirAll(dataDir, 0o755))

	bsDB, err := dbm.NewDB("blockstore", dbm.GoLevelDBBackend, dataDir)
	require.NoError(t, err)
	defer func() { require.NoError(t, bsDB.Close()) }()

	stDB, err := dbm.NewDB("state", dbm.GoLevelDBBackend, dataDir)
	require.NoError(t, err)
	defer func() { require.NoError(t, stDB.Close()) }()

	bs := cmtstore.NewBlockStore(bsDB)
	stStore := cmtstate.NewStore(stDB, cmtstate.StoreOptions{})

	privKey := ed25519.GenPrivKey()
	val := cmttypes.NewValidator(privKey.PubKey(), 10)
	valSet := cmttypes.NewValidatorSet([]*cmttypes.Validator{val})
	params := cmttypes.DefaultConsensusParams()

	state := cmtstate.State{
		Version:                          cmtstate.InitStateVersion,
		ChainID:                          "mechain_2404-1",
		InitialHeight:                    1,
		Validators:                       valSet,
		NextValidators:                   valSet,
		LastValidators:                   valSet,
		LastHeightValidatorsChanged:      1,
		ConsensusParams:                  *params,
		LastHeightConsensusParamsChanged: 1,
	}
	require.NoError(t, stStore.Bootstrap(state))

	var lastBlockID cmttypes.BlockID
	lastCommit := &cmttypes.Commit{}
	for h := int64(1); h <= totalBlocks; h++ {
		header := cmttypes.Header{
			Version:            cmtprotoversion.Consensus{Block: cmtversion.BlockProtocol},
			ChainID:            state.ChainID,
			Height:             h,
			Time:               time.Unix(1700000000+h, 0).UTC(),
			LastBlockID:        lastBlockID,
			LastCommitHash:     lastCommit.Hash(),
			DataHash:           (&cmttypes.Data{}).Hash(),
			ValidatorsHash:     valSet.Hash(),
			NextValidatorsHash: valSet.Hash(),
			ConsensusHash:      params.Hash(),
			ProposerAddress:    val.Address,
		}
		block := &cmttypes.Block{
			Header:     header,
			LastCommit: lastCommit,
		}
		block.Evidence.Evidence = nil
		block.Header.EvidenceHash = block.Evidence.Hash()
		parts, err := block.MakePartSet(cmttypes.BlockPartSizeBytes)
		require.NoError(t, err)

		blockID := cmttypes.BlockID{Hash: block.Hash(), PartSetHeader: parts.Header()}
		commit := &cmttypes.Commit{
			Height:  h,
			BlockID: blockID,
			Signatures: []cmttypes.CommitSig{
				{
					BlockIDFlag:      cmttypes.BlockIDFlagCommit,
					ValidatorAddress: val.Address,
					Timestamp:        header.Time,
					Signature:        []byte("sig"),
				},
			},
		}
		bs.SaveBlock(block, parts, commit)

		state.LastBlockHeight = h
		state.LastBlockID = blockID
		state.LastBlockTime = header.Time
		require.NoError(t, stStore.Save(state))

		lastBlockID = blockID
		lastCommit = commit
	}
}

func TestPruneApplicationBatchedAndCompact(t *testing.T) {
	home := t.TempDir()
	bankKey, stakingKey := setupTestAppDB(t, home, 25)

	// Seed stale s/pruneheights with heights both below and at/above pruneEnd (23).
	dataDir := filepath.Join(home, "data")
	db, err := dbm.NewDB("application", dbm.GoLevelDBBackend, dataDir)
	require.NoError(t, err)
	require.NoError(t, db.SetSync(pruneHeightsKey, encodeHeights(1, 5, 22, 23, 24)))
	require.NoError(t, db.Close())

	var out bytes.Buffer
	cmd := PruneCmd(newStubAppCreator(bankKey, stakingKey), home)
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"everything", "--home", home, "--batch-size", "5", "--compact-every", "2"})
	require.NoError(t, cmd.Execute())

	output := out.String()
	require.Contains(t, output, "auto-detected earliest IAVL height: 1")
	require.Contains(t, output, "running periodic compaction after batch #2")
	require.Contains(t, output, "batches=5")

	// Verify DB state after pruning.
	db, err = dbm.NewDB("application", dbm.GoLevelDBBackend, dataDir)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()

	require.Equal(t, int64(25), rootmulti.GetLatestVersion(db))

	earliestBank, err := earliestIAVLVersion(db, banktypes.StoreKey)
	require.NoError(t, err)
	require.Equal(t, int64(23), earliestBank)

	earliestStaking, err := earliestIAVLVersion(db, stakingtypes.StoreKey)
	require.NoError(t, err)
	require.Equal(t, int64(23), earliestStaking)

	// Verify stale s/pruneheights entries < 23 were cleaned while >= 23 remain.
	remaining, err := db.Get(pruneHeightsKey)
	require.NoError(t, err)
	require.Equal(t, encodeHeights(23, 24), remaining)

	// Verify pruned versions cannot be loaded while retained versions and latest state work.
	rs := rootmulti.NewStore(db, log.NewNopLogger())
	rs.SetLazyLoading(true)
	rs.MountStoreWithDB(bankKey, storetypes.StoreTypeIAVL, nil)
	rs.MountStoreWithDB(stakingKey, storetypes.StoreTypeIAVL, nil)
	require.NoError(t, rs.LoadLatestVersion())

	_, err = rs.CacheMultiStoreWithVersion(1)
	require.Error(t, err)
	_, err = rs.CacheMultiStoreWithVersion(22)
	require.Error(t, err)

	cms23, err := rs.CacheMultiStoreWithVersion(23)
	require.NoError(t, err)
	require.Equal(t, []byte("v23"), cms23.GetKVStore(bankKey).Get([]byte("balance")))

	require.Equal(t, []byte("v25"), rs.GetKVStore(bankKey).Get([]byte("balance")))
	require.Equal(t, []byte("p25"), rs.GetKVStore(stakingKey).Get([]byte("power")))
}

func TestPruneApplicationCustomAndFromHeight(t *testing.T) {
	home := t.TempDir()
	bankKey, stakingKey := setupTestAppDB(t, home, 20)

	var out bytes.Buffer
	cmd := PruneCmd(newStubAppCreator(bankKey, stakingKey), home)
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{
		"custom",
		"--home", home,
		"--pruning-keep-recent", "5",
		"--from-height", "6",
		"--batch-size", "4",
		"--skip-compact",
	})
	require.NoError(t, cmd.Execute())

	dataDir := filepath.Join(home, "data")
	db, err := dbm.NewDB("application", dbm.GoLevelDBBackend, dataDir)
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()

	rs := rootmulti.NewStore(db, log.NewNopLogger())
	rs.SetLazyLoading(true)
	rs.MountStoreWithDB(bankKey, storetypes.StoreTypeIAVL, nil)
	rs.MountStoreWithDB(stakingKey, storetypes.StoreTypeIAVL, nil)
	require.NoError(t, rs.LoadLatestVersion())

	// Heights < 6 untouched, [6, 14] pruned, [15, 20] kept.
	_, err = rs.CacheMultiStoreWithVersion(5)
	require.NoError(t, err)
	_, err = rs.CacheMultiStoreWithVersion(6)
	require.Error(t, err)
	_, err = rs.CacheMultiStoreWithVersion(14)
	require.Error(t, err)
	_, err = rs.CacheMultiStoreWithVersion(15)
	require.NoError(t, err)
}

func TestPruneCompactAndCompactOnly(t *testing.T) {
	home := t.TempDir()
	bankKey, stakingKey := setupTestAppDB(t, home, 5)
	setupTestCometBFTDBs(t, home, 5)

	var out bytes.Buffer
	cmd := PruneCmd(newStubAppCreator(bankKey, stakingKey), home)
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--compact-only", "--db", "all", "--home", home})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "compacted application.db")
	require.Contains(t, out.String(), "compacted blockstore.db")
	require.Contains(t, out.String(), "compacted state.db")

	out.Reset()
	cmd2 := PruneCmd(newStubAppCreator(bankKey, stakingKey), home)
	cmd2.SetOut(&out)
	cmd2.SetErr(&out)
	cmd2.SetArgs([]string{"compact", "--db", "application", "--home", home})
	require.NoError(t, cmd2.Execute())
	require.Contains(t, out.String(), "compacted application.db")

	out.Reset()
	cmd3 := PruneCmd(newStubAppCreator(bankKey, stakingKey), home)
	cmd3.SetOut(&out)
	cmd3.SetErr(&out)
	cmd3.SetArgs([]string{"compact", "--db", "unknown", "--home", home})
	require.ErrorContains(t, cmd3.Execute(), "unsupported --db target")
}

func TestPruneCometBFT(t *testing.T) {
	home := t.TempDir()
	setupTestCometBFTDBs(t, home, 12)

	var out bytes.Buffer
	cmd := PruneCmd(nil, home)
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"cometbft", "--keep-blocks", "4", "--home", home})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "pruned 8 blocks from blockstore.db")

	dataDir := filepath.Join(home, "data")
	bsDB, err := dbm.NewDB("blockstore", dbm.GoLevelDBBackend, dataDir)
	require.NoError(t, err)
	defer func() { require.NoError(t, bsDB.Close()) }()

	bs := cmtstore.NewBlockStore(bsDB)
	require.Equal(t, int64(9), bs.Base())
	require.Equal(t, int64(12), bs.Height())
	require.Nil(t, bs.LoadBlock(8))
	require.NotNil(t, bs.LoadBlock(9))
	require.NotNil(t, bs.LoadBlock(12))

	stDB, err := dbm.NewDB("state", dbm.GoLevelDBBackend, dataDir)
	require.NoError(t, err)
	defer func() { require.NoError(t, stDB.Close()) }()

	stStore := cmtstate.NewStore(stDB, cmtstate.StoreOptions{})
	_, err = stStore.LoadValidators(9)
	require.NoError(t, err)
	_, err = stStore.LoadValidators(12)
	require.NoError(t, err)
	_, err = stStore.LoadConsensusParams(9)
	require.NoError(t, err)
}

func TestPruneStatus(t *testing.T) {
	home := t.TempDir()
	setupTestAppDB(t, home, 10)
	setupTestCometBFTDBs(t, home, 10)

	var out bytes.Buffer
	cmd := PruneCmd(nil, home)
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"status", "--detail", "--home", home})
	require.NoError(t, cmd.Execute())

	output := out.String()
	require.Contains(t, output, "application.db")
	require.Contains(t, output, "latest_height:   10")
	require.Contains(t, output, "earliest_height: 1")
	require.Contains(t, output, "retained_span:   10 heights")
	require.Contains(t, output, "bank")
	require.Contains(t, output, "staking")
	require.Contains(t, output, "base=1, latest=10 (10 blocks)")
	require.Contains(t, output, "last_block_height=10")
}

func TestPruneFlagValidation(t *testing.T) {
	home := t.TempDir()

	for _, tc := range []struct {
		args    []string
		wantErr string
	}{
		{[]string{"everything", "--home", home, "--batch-size", "0"}, "--batch-size must be greater than 0"},
		{[]string{"everything", "--home", home, "--from-height", "-1"}, "--from-height must be >= 0"},
		{[]string{"everything", "--home", home, "--compact-every", "-1"}, "--compact-every must be >= 0"},
		{[]string{"invalid-strategy", "--home", home}, "unknown pruning strategy"},
		{[]string{"cometbft", "--home", home, "--keep-blocks", "0"}, "--keep-blocks must be >= 1"},
	} {
		var out bytes.Buffer
		cmd := PruneCmd(nil, home)
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(tc.args)
		err := cmd.Execute()
		require.ErrorContains(t, err, tc.wantErr)
	}

	// Strategy "nothing" is a clean no-op even without opening DB.
	var out bytes.Buffer
	cmd := PruneCmd(nil, home)
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"nothing", "--home", home})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "nothing to delete")
}
