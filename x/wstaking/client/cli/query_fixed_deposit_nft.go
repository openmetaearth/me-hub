package cli

import (
	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"
	"github.com/spf13/cobra"

	wnfttypes "github.com/openmetaearth/me-hub/x/wnft/types"
	"github.com/openmetaearth/me-hub/x/wstaking/types"
)

func CmdFixedDepositByTokenId() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "show-fixed-deposit-by-token-id [token-id]",
		Short: "Query an NFT certificate and its unredeemed fixed deposit",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if _, err := wnfttypes.ParseFixedDepositTokenID(args[0]); err != nil {
				return err
			}
			clientCtx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}
			response, err := types.NewQueryClient(clientCtx).FixedDepositByTokenId(cmd.Context(), &types.QueryFixedDepositByTokenIdRequest{TokenId: args[0]})
			if err != nil {
				return err
			}
			return clientCtx.PrintProto(response)
		},
	}
	flags.AddQueryFlagsToCmd(cmd)
	return cmd
}
