package cli

import (
	"fmt"
	"strings"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"
	"github.com/cosmos/cosmos-sdk/client/tx"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/version"
	"github.com/spf13/cobra"

	"github.com/openmetaearth/me-hub/x/wstaking/types"
)

func NewUndelegateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "undelegate [amount]",
		Args:  cobra.ExactArgs(1),
		Short: "undelegate liquid tokens from a validator",
		Long: strings.TrimSpace(
			fmt.Sprintf(`undelegate an amount of liquid coins from a validator to your wallet.
Example:
$ %s tx staking undelegate 1000mec --validator-address <region-operator> --from mykey
`,
				version.AppName,
			),
		),
		RunE: func(cmd *cobra.Command, args []string) error {
			clientCtx, err := client.GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			amount, err := sdk.ParseCoinNormalized(args[0])
			if err != nil {
				return err
			}
			valAddr, err := regionOperatorFlag(cmd.Flags())
			if err != nil {
				return err
			}
			msg := types.NewMsgUndelegate(clientCtx.GetFromAddress(), valAddr, amount)
			return tx.GenerateOrBroadcastTxCLI(clientCtx, cmd.Flags(), msg)
		},
	}
	cmd.Flags().AddFlagSet(FlagSetValidatorAddress())
	_ = cmd.MarkFlagRequired(FlagValidatorAddress)
	flags.AddTxFlagsToCmd(cmd)

	return cmd
}
