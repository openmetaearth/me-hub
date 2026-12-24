package app_test

import (
	"math/big"
	"testing"

	"cosmossdk.io/log"
	dbm "github.com/cosmos/cosmos-db"
	"github.com/cosmos/cosmos-sdk/testutil/sims"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	evmtypes "github.com/evmos/ethermint/x/evm/types"
	"github.com/stretchr/testify/require"

	"github.com/openmetaearth/me-hub/app"
	"github.com/openmetaearth/me-hub/app/params"
)

func TestEthereumTxSignerAfterDecode(t *testing.T) {
	a := app.New(log.NewNopLogger(), dbm.NewMemDB(), nil, true, nil, t.TempDir(), 0,
		app.MakeEncodingConfig(), sims.AppOptionsMap{"skip-wasm-init": true})
	t.Cleanup(func() { require.NoError(t, a.Close()) })
	txConfig := a.GetTxConfig()

	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	chainID := big.NewInt(2404)
	signed, err := ethtypes.SignNewTx(key, ethtypes.LatestSignerForChainID(chainID), &ethtypes.DynamicFeeTx{
		ChainID:   chainID,
		Gas:       60_000,
		GasFeeCap: big.NewInt(2),
		GasTipCap: big.NewInt(1),
		Value:     new(big.Int),
		Data:      []byte{0x00},
	})
	require.NoError(t, err)

	msg := new(evmtypes.MsgEthereumTx)
	require.NoError(t, msg.FromEthereumTx(signed))
	tx, err := msg.BuildTx(txConfig.NewTxBuilder(), params.BaseDenom)
	require.NoError(t, err)
	require.Empty(t, msg.From, "Ethereum transactions do not carry a trusted From field")
	wire, err := txConfig.TxEncoder()(tx)
	require.NoError(t, err)
	decoded, err := txConfig.TxDecoder()(wire)
	require.NoError(t, err)

	// BaseApp calls GetMsgsV2 when processing the broadcast transaction.
	msgs, err := decoded.GetMsgsV2()
	require.NoError(t, err)
	require.Len(t, msgs, 1)
	signers, err := a.AppCodec().GetMsgV2Signers(msgs[0])
	require.NoError(t, err)
	require.Equal(t, [][]byte{crypto.PubkeyToAddress(key.PublicKey).Bytes()}, signers)
}
