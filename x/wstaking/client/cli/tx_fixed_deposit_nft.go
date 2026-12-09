package cli

import (
	"strconv"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"
	"github.com/cosmos/cosmos-sdk/client/tx"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/spf13/cobra"

	"github.com/openmetaearth/me-hub/x/wstaking/types"
)

const (
	flagFixedDepositNftURI     = "uri"
	flagFixedDepositNftURIHash = "uri-hash"
)

func fixedDepositNftInfo(cmd *cobra.Command) (*types.FixedDepositNftInfo, error) {
	uri, err := cmd.Flags().GetString(flagFixedDepositNftURI)
	if err != nil {
		return nil, err
	}
	hash, err := cmd.Flags().GetString(flagFixedDepositNftURIHash)
	if err != nil {
		return nil, err
	}
	info := &types.FixedDepositNftInfo{Uri: uri, UriHash: hash}
	return info, nil
}

func addFixedDepositNftFlags(cmd *cobra.Command) {
	cmd.Flags().String(flagFixedDepositNftURI, "", "URI of the fixed deposit NFT (required)")
	cmd.Flags().String(flagFixedDepositNftURIHash, "", "Optional URI hash")
	_ = cmd.MarkFlagRequired(flagFixedDepositNftURI)
	flags.AddTxFlagsToCmd(cmd)
}

func NewFixedDepositNftCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "deposit-fixed-nft [principal] [term] --uri <uri> --uri-hash <hash>",
		Short: "Create a fixed deposit and its transferable NFT",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			principal, err := sdk.ParseCoinNormalized(args[0])
			if err != nil {
				return err
			}
			term, err := strconv.ParseInt(args[1], 10, 64)
			if err != nil {
				return err
			}
			info, err := fixedDepositNftInfo(cmd)
			if err != nil {
				return err
			}
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			msg := types.NewMsgDoFixedDepositNft(clientCtx.GetFromAddress().String(), principal, term, info)
			if err = msg.ValidateBasic(); err != nil {
				return err
			}
			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}
	addFixedDepositNftFlags(cmd)
	return cmd
}

func NewBindFixedDepositNftCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "bind-fixed-deposit-nft [id] --uri <uri> --uri-hash <hash>",
		Short: "Bind an unexpired ordinary fixed deposit to a new NFT",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := strconv.ParseUint(args[0], 10, 64)
			if err != nil {
				return err
			}
			info, err := fixedDepositNftInfo(cmd)
			if err != nil {
				return err
			}
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			msg := types.NewMsgBindFixedDepositNft(clientCtx.GetFromAddress().String(), id, info)
			if err = msg.ValidateBasic(); err != nil {
				return err
			}
			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}
	addFixedDepositNftFlags(cmd)
	return cmd
}
