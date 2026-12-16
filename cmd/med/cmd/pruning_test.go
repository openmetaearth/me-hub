package cmd

import (
	"bytes"
	"context"
	"testing"

	abci "github.com/cometbft/cometbft/abci/types"
	cmtbytes "github.com/cometbft/cometbft/libs/bytes"
	rpcclient "github.com/cometbft/cometbft/rpc/client"
	coretypes "github.com/cometbft/cometbft/rpc/core/types"
	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/stretchr/testify/require"

	"github.com/openmetaearth/me-hub/types/node"
)

type retentionRPC struct {
	client.CometRPC
	t *testing.T
}

func (c retentionRPC) ABCIQueryWithOptions(_ context.Context, path string, data cmtbytes.HexBytes, opts rpcclient.ABCIQueryOptions) (*coretypes.ResultABCIQuery, error) {
	require.Zero(c.t, opts.Height, "even an unavailable height must be checked against current state")
	var value []byte
	var err error
	switch path {
	case "/metaearth.node.v1.Query/Pruning":
		var req node.QueryPruningRequest
		require.NoError(c.t, req.Unmarshal(data))
		require.True(c.t, req.Detail)
		value, err = (&node.QueryPruningResponse{LatestHeight: 123}).Marshal()
	case "/metaearth.node.v1.Query/StateAvailable":
		var req node.QueryStateAvailableRequest
		require.NoError(c.t, req.Unmarshal(data))
		require.EqualValues(c.t, 42, req.Height)
		value, err = (&node.QueryStateAvailableResponse{Height: 42, LatestHeight: 123, Reason: "version_not_available"}).Marshal()
	default:
		c.t.Fatalf("unexpected query %s", path)
	}
	return &coretypes.ResultABCIQuery{Response: abci.ResponseQuery{Value: value, Height: 123}}, err
}

func TestNodeQueryCmd(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		want    string
		wantErr string
	}{
		{[]string{"pruning", "--detail"}, `"latest_height":"123"`, ""},
		{[]string{"state-available", "42"}, `"reason":"version_not_available"`, ""},
		{[]string{"state-available", "0"}, "", "positive integer"},
		{[]string{"state-available", "invalid"}, "", "positive integer"},
		{[]string{"state-available", "42", "--height", "42"}, "", "do not support --height"},
		{[]string{"pruning", "--height", "42"}, "", "do not support --height"},
	} {
		var output bytes.Buffer
		ctx := client.Context{}.WithClient(retentionRPC{t: t}).WithOutput(&output).
			WithCodec(codec.NewProtoCodec(codectypes.NewInterfaceRegistry()))
		cmd := nodeQueryCmd()
		cmd.SilenceUsage, cmd.SilenceErrors = true, true
		cmd.SetArgs(append(tc.args, "-o", "json"))
		err := cmd.ExecuteContext(context.WithValue(context.Background(), client.ClientContextKey, &ctx))
		if tc.wantErr != "" {
			require.ErrorContains(t, err, tc.wantErr)
		} else {
			require.NoError(t, err)
			require.Contains(t, output.String(), tc.want)
		}
	}
}
