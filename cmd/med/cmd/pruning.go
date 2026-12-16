package cmd

import (
	"errors"
	"strconv"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/client/flags"
	"github.com/spf13/cobra"

	"github.com/openmetaearth/me-hub/types/node"
)

func nodeQueryCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "node", Short: "Inspect the selected node's local application state", RunE: client.ValidateCmd}
	var detail bool
	pruning := &cobra.Command{
		Use: "pruning", Short: "Show the last retention check and effective pruning settings", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}
			res, err := node.NewQueryClient(ctx).Pruning(cmd.Context(), &node.QueryPruningRequest{Detail: detail})
			if err != nil {
				return err
			}
			return ctx.PrintProto(res)
		},
	}
	pruning.Flags().BoolVar(&detail, "detail", false, "Include per-store version estimates")
	available := &cobra.Command{
		Use: "state-available [height]", Short: "Check if the node can load a committed application height now", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			height, err := strconv.ParseInt(args[0], 10, 64)
			if err != nil || height <= 0 {
				return errors.New("height must be a positive integer")
			}
			ctx, err := client.GetClientQueryContext(cmd)
			if err != nil {
				return err
			}
			res, err := node.NewQueryClient(ctx).StateAvailable(cmd.Context(), &node.QueryStateAvailableRequest{Height: height})
			if err != nil {
				return err
			}
			return ctx.PrintProto(res)
		},
	}
	for _, sub := range []*cobra.Command{pruning, available} {
		flags.AddQueryFlagsToCmd(sub)
		// These queries describe the node now. A historical ABCI context
		// would fail before the handler runs if the state was pruned.
		sub.Flags().Lookup(flags.FlagHeight).Hidden = true
		sub.PreRunE = func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed(flags.FlagHeight) {
				return errors.New("node queries do not support --height; use state-available HEIGHT")
			}
			return nil
		}
		cmd.AddCommand(sub)
	}
	return cmd
}
