package cli

import (
	"github.com/cosmos/cosmos-sdk/client"
	"github.com/spf13/cobra"

	"github.com/openmetaearth/me-hub/x/wstaking/types"
)

// GetQueryCmd returns the cli query commands for this module
func GetQueryCmd() *cobra.Command {
	stakingQueryCmd := &cobra.Command{
		Use:                        types.ModuleName,
		Short:                      "Querying commands for the staking module",
		DisableFlagParsing:         true,
		SuggestionsMinimumDistance: 2,
		RunE:                       client.ValidateCmd,
	}

	stakingQueryCmd.AddCommand(
		GetCmdQueryUnbondingDelegations(),
		GetCmdQueryValidator(),
		GetCmdQueryValidators(),
		GetCmdQueryValidatorUnbondingDelegations(),
		GetCmdQueryHistoricalInfo(),
		GetCmdQueryParams(),
	)

	stakingQueryCmd.AddCommand(
		GetCmdQueryRegion(),
		GetCmdQueryAllRegion(),
		GetCmdQueryRegionWithdrawer(),
		GetCmdQueryDelegatorRewards(),
		GetCmdQueryDelegation(),
		CmdQueryAllDelegations(),
		GetCmdQueryStakes(),
	)

	stakingQueryCmd.AddCommand(
		CmdListFixedDeposit(),
		CmdShowFixedDeposit(),
		CmdShowFixedDepositSctPrompt(),
		CmdFixedDepositByTokenId(),
		CmdFixedDepositByRegion(),
		CmdFixedDepositByAcct(),
		CmdListFixedDepositCfg(),
		CmdQueryFixedDepositCfg(),
		CmdShowFixedDepositTotalAmount(),
		CmdShowFixedDepositAmountByAcct(),
		CmdShowAllRecord(),
		CmdShowRecordByAddress(),
		CmdShowReviewRecord(),
	)

	return stakingQueryCmd
}
