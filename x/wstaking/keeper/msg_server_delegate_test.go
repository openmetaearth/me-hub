package keeper_test

import (
	tmproto "github.com/cometbft/cometbft/proto/tendermint/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	mintypes "github.com/cosmos/cosmos-sdk/x/mint/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	"github.com/openmetaearth/me-hub/app/apptesting"
	"github.com/openmetaearth/me-hub/app/params"
	"github.com/openmetaearth/me-hub/x/wmint"
	"github.com/openmetaearth/me-hub/x/wstaking"
	"github.com/openmetaearth/me-hub/x/wstaking/types"
)

func (s *KeeperTestSuite) TestDelegate() {
	s.SetupTest()

	newMeEarthRegion := types.MsgNewRegion{
		Creator:         s.Dao.GlobalDao,
		Name:            types.MeEarthRegionName,
		OperatorAddress: s.meEarthValidator.OperatorAddress,
	}
	_, err := s.msgServer.NewRegion(s.Ctx, &newMeEarthRegion)
	s.Require().NoError(err)

	region, _ := s.App.StakingKeeper.GetRegion(s.Ctx, types.MeEarthRegionId)

	err = s.App.BankKeeper.SendCoinsFromModuleToAccount(s.Ctx, mintypes.ModuleName, sdk.MustAccAddressFromBech32(region.GetRegionTreasureAddr()), sdk.Coins{sdk.NewInt64Coin(params.BaseDenom, 2000000000000)})
	s.Require().NoError(err)

	tests := []struct {
		name             string
		account          string
		amount           sdk.Coin
		reward           float64
		height           int64
		validatorAddress string
		expErr           error
	}{
		{
			name:             "did delegate",
			account:          s.Dao.GlobalDao,
			amount:           sdk.NewCoin(params.BaseDenom, sdk.NewInt(1000000)),
			height:           5,
			reward:           0.1981862,
			validatorAddress: s.meEarthValidator.OperatorAddress,
			expErr:           nil,
		},
		{
			name:             "un did delegate",
			account:          s.Dao.AirdropAddress,
			amount:           sdk.NewCoin(params.BaseDenom, sdk.NewInt(1000000)),
			height:           5,
			reward:           0,
			validatorAddress: s.experienceValidator.OperatorAddress,
			expErr:           nil,
		},
	}
	for _, test := range tests {
		s.Run(test.name, func() {
			msg := stakingtypes.MsgDelegate{
				DelegatorAddress: test.account,
				ValidatorAddress: test.validatorAddress,
				Amount:           test.amount,
			}
			_, err := s.msgServer.Delegate(s.Ctx, &msg)
			s.Require().ErrorIs(err, test.expErr)

			// check nft class
			if test.expErr == nil {
				withdrawRewardMsg := types.MsgWithdrawDelegatorReward{
					DelegatorAddress: test.account,
					ValidatorAddress: test.validatorAddress,
				}

				s.Ctx = s.App.BaseApp.NewContext(false, tmproto.Header{}).WithBlockHeight(test.height).WithChainID(apptesting.TestChainID)
				for i := 0; i < int(test.height); i++ {
					wmint.BeginBlocker(s.Ctx, s.App.MintKeeper, nil)
					wstaking.BeginBlock(s.Ctx, s.App.StakingKeeper)
				}

				rewards, err := s.msgServer.DelegationRewards(s.Ctx, &types.QueryDelegationRewardsRequest{
					DelegatorAddress: test.account,
					ValidatorAddress: test.validatorAddress,
				})
				s.Require().NoError(err)
				_, err = s.msgServer.WithdrawDelegatorReward(s.Ctx, &withdrawRewardMsg)
				s.Require().NoError(err)
				if len(rewards.Rewards) > 0 {
					s.Require().Equal(rewards.Rewards[0].Amount.MustFloat64(), test.reward)
				} else {
					s.Require().Equal(float64(0), test.reward)
				}
			}
		})
	}
}

func (s *KeeperTestSuite) TestUnDelegate() {
	s.SetupTest()

	newMeEarthRegion := types.MsgNewRegion{
		Creator:         s.Dao.GlobalDao,
		Name:            types.MeEarthRegionName,
		OperatorAddress: s.meEarthValidator.OperatorAddress,
	}
	_, err := s.msgServer.NewRegion(s.Ctx, &newMeEarthRegion)
	s.Require().NoError(err)

	region, _ := s.App.StakingKeeper.GetRegion(s.Ctx, types.MeEarthRegionId)

	err = s.App.BankKeeper.SendCoinsFromModuleToAccount(s.Ctx, mintypes.ModuleName, sdk.MustAccAddressFromBech32(region.GetRegionTreasureAddr()), sdk.Coins{sdk.NewInt64Coin(params.BaseDenom, 1000000000000)})
	s.Require().NoError(err)

	tests := []struct {
		name    string
		account string
		amount  sdk.Coin
		reward  float64
		height  int64
		expErr  error
	}{
		{
			name:    "un did undelegate",
			account: s.Dao.AirdropAddress,
			amount:  sdk.NewCoin(params.BaseDenom, sdk.NewInt(1000000)),
			height:  5,
			reward:  0.1981862,
			expErr:  nil,
		},
	}
	for _, test := range tests {
		s.Run(test.name, func() {
			msg := stakingtypes.MsgDelegate{
				DelegatorAddress: test.account,
				ValidatorAddress: s.experienceValidator.OperatorAddress,
				Amount:           test.amount,
			}
			_, err := s.msgServer.Delegate(s.Ctx, &msg)
			s.Require().ErrorIs(err, test.expErr)

			// check nft class
			if test.expErr == nil {
				undelegateRewardMsg := stakingtypes.MsgUndelegate{
					DelegatorAddress: test.account,
					ValidatorAddress: s.experienceValidator.OperatorAddress,
					Amount:           test.amount,
				}

				s.Ctx = s.App.BaseApp.NewContext(false, tmproto.Header{}).WithBlockHeight(test.height).WithChainID(apptesting.TestChainID)
				for i := 0; i < int(test.height); i++ {
					wmint.BeginBlocker(s.Ctx, s.App.MintKeeper, nil)
					wstaking.BeginBlock(s.Ctx, s.App.StakingKeeper)
				}

				rewards, err := s.msgServer.DelegationRewards(s.Ctx, &types.QueryDelegationRewardsRequest{
					DelegatorAddress: test.account,
					ValidatorAddress: "",
				})
				s.Require().NoError(err)
				_, err = s.msgServer.Undelegate(s.Ctx, &undelegateRewardMsg)
				s.Require().NoError(err)
				s.Require().Equal(rewards.Rewards[0].Amount.MustFloat64(), test.reward)
			}
		})
	}
}

func (s *KeeperTestSuite) TestSignedRegionOperatorRequired() {
	for _, requested := range []string{"", s.meEarthValidator.OperatorAddress} {
		msg := stakingtypes.MsgDelegate{DelegatorAddress: s.Dao.AirdropAddress, ValidatorAddress: requested, Amount: sdk.NewInt64Coin(params.BaseDenom, 1000000)}
		_, err := s.msgServer.Delegate(s.Ctx, &msg)
		s.Require().ErrorContains(err, "expected region operator")
		s.Require().Equal(requested, msg.ValidatorAddress)

		unbond := stakingtypes.MsgUndelegate{DelegatorAddress: msg.DelegatorAddress, ValidatorAddress: requested, Amount: msg.Amount}
		_, err = s.msgServer.Undelegate(s.Ctx, &unbond)
		s.Require().ErrorContains(err, "expected region operator")
		s.Require().Equal(requested, unbond.ValidatorAddress)
	}
}

func (s *KeeperTestSuite) TestUnbondExactAmount() {
	k := s.App.StakingKeeper
	account := s.TestAccs[0]
	operator := s.experienceValidator.GetOperator()
	for _, isMeid := range []bool{true, false} {
		for _, tc := range []struct {
			request int64
			wantErr bool
		}{
			{1000000, false}, // remainder exactly at minimum
			{1000001, true},  // remainder below minimum
			{2000000, false}, // explicit full exit
			{2000001, true},  // must not clamp to balance
		} {
			ctx, _ := s.Ctx.CacheContext()
			d := stakingtypes.NewDelegation(account, operator, sdk.ZeroDec())
			if isMeid {
				d.Amount = sdk.NewInt(2000000)
			} else {
				d.UnMeidAmount = sdk.NewInt(2000000)
			}
			k.SetDelegation(ctx, d)
			amount, err := k.Unbond(ctx, sdk.NewInt(tc.request), isMeid, d)
			after, found := k.GetDelegation(ctx, account, operator)
			if tc.wantErr {
				s.Require().Error(err)
				s.Require().True(found)
				s.Require().Equal(d, after)
				continue
			}
			s.Require().NoError(err)
			s.Require().Equal(sdk.NewInt(tc.request), amount)
			s.Require().Equal(tc.request != 2000000, found)
			if found {
				s.Require().Equal(sdk.NewInt(2000000-tc.request), after.Amount.Add(after.UnMeidAmount))
			}
		}
	}
}

func (s *KeeperTestSuite) TestUnDelegateRejectsAmountExceedingValidatorDelegationAmount() {
	s.SetupTest()

	region, found := s.App.StakingKeeper.GetRegion(s.Ctx, types.ExperienceRegionId)
	s.Require().True(found)

	err := s.App.BankKeeper.SendCoinsFromModuleToAccount(
		s.Ctx,
		mintypes.ModuleName,
		sdk.MustAccAddressFromBech32(region.GetRegionTreasureAddr()),
		sdk.Coins{sdk.NewInt64Coin(params.BaseDenom, 1000000000000)},
	)
	s.Require().NoError(err)

	delegateAmount := sdk.NewCoin(params.BaseDenom, sdk.NewInt(1000000))
	_, err = s.msgServer.Delegate(s.Ctx, &stakingtypes.MsgDelegate{
		DelegatorAddress: s.Dao.AirdropAddress,
		ValidatorAddress: region.OperatorAddress,
		Amount:           delegateAmount,
	})
	s.Require().NoError(err)

	region, found = s.App.StakingKeeper.GetRegion(s.Ctx, types.ExperienceRegionId)
	s.Require().True(found)
	valAddr, err := sdk.ValAddressFromBech32(region.OperatorAddress)
	s.Require().NoError(err)
	validator, found := s.App.StakingKeeper.GetValidator(s.Ctx, valAddr)
	s.Require().True(found)
	s.Require().Equal(delegateAmount.Amount.String(), validator.DelegationAmount.String())

	undelegateAmount := sdk.NewCoin(params.BaseDenom, delegateAmount.Amount.Add(sdk.OneInt()))
	_, err = s.msgServer.Undelegate(s.Ctx, &stakingtypes.MsgUndelegate{
		DelegatorAddress: s.Dao.AirdropAddress,
		ValidatorAddress: region.OperatorAddress,
		Amount:           undelegateAmount,
	})
	s.Require().ErrorIs(err, types.ErrValidatorDelegationAmount)

	validator, found = s.App.StakingKeeper.GetValidator(s.Ctx, valAddr)
	s.Require().True(found)
	s.Require().Equal(delegateAmount.Amount.String(), validator.DelegationAmount.String())
	region, found = s.App.StakingKeeper.GetRegion(s.Ctx, types.ExperienceRegionId)
	s.Require().True(found)
	s.Require().Equal(delegateAmount.Amount.String(), region.DelegateAmount.String())
}
