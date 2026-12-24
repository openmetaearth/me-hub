package keeper_test

import (
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"

	wnfttypes "github.com/openmetaearth/me-hub/x/wnft/types"
	"github.com/openmetaearth/me-hub/x/wstaking/types"
)

func (s *KeeperTestSuite) TestQueryFixedDepositNft() {
	tests := []struct {
		name string
		run  func()
	}{
		{
			name: "queries receipt at maturity through gRPC",
			run: func() {
				owner := s.prepareNftFixedDeposit()
				created, err := s.msgServer.DoFixedDepositNft(s.Ctx, types.NewMsgDoFixedDepositNft(owner.String(), sdk.NewInt64Coin("umec", 100_000_000), 30, receiptInfo()))
				s.Require().NoError(err)
				deposit, _ := s.Keeper().GetFixedDeposit(s.Ctx, created.Id)
				s.Ctx = s.Ctx.WithBlockTime(deposit.EndTime)
				// The gRPC codec must round-trip the typed NFT.Data Any.
				queried, err := s.queryClient.FixedDepositByTokenId(s.Ctx, &types.QueryFixedDepositByTokenIdRequest{TokenId: created.TokenId})
				s.Require().NoError(err)
				s.Require().Equal(created.TokenId, queried.Nft.Id)
				s.Require().NotNil(queried.FixedDeposit)
			},
		},
		{
			name: "rejects receipt without a matching deposit",
			run: func() {
				owner := s.prepareNftFixedDeposit()
				created, err := s.msgServer.DoFixedDepositNft(s.Ctx, types.NewMsgDoFixedDepositNft(owner.String(), sdk.NewInt64Coin("umec", 100_000_000), 30, receiptInfo()))
				s.Require().NoError(err)
				s.Keeper().RemoveFixedDeposit(s.Ctx, created.Id)
				_, err = s.Keeper().FixedDepositByTokenId(s.Ctx, &types.QueryFixedDepositByTokenIdRequest{TokenId: created.TokenId})
				s.Require().ErrorIs(err, types.ErrInvalidFixedDepositNft)
			},
		},
		{
			name: "rejects invalid receipt association",
			run: func() {
				owner := s.prepareNftFixedDeposit()
				created, err := s.msgServer.DoFixedDeposit(s.Ctx, types.NewMsgDoFixedDeposit(owner.String(), sdk.NewInt64Coin("umec", 100_000_000), 30))
				s.Require().NoError(err)
				bound, err := s.msgServer.BindFixedDepositNft(s.Ctx, types.NewMsgBindFixedDepositNft(owner.String(), created.Id, receiptInfo()))
				s.Require().NoError(err)
				token, _ := s.App.WNFTKeeper.GetNFT(s.Ctx, wnfttypes.FixedDepositCertificateClassID, bound.TokenId)
				token.Data, err = codectypes.NewAnyWithValue(&wnfttypes.FixedDepositNftData{FixedDepositId: created.Id + 1, SettlementRegionId: types.MeEarthRegionId})
				s.Require().NoError(err)
				s.Require().NoError(s.App.WNFTKeeper.Update(s.Ctx, token))
				_, err = s.Keeper().FixedDepositByTokenId(s.Ctx, &types.QueryFixedDepositByTokenIdRequest{TokenId: bound.TokenId})
				s.Require().ErrorIs(err, types.ErrInvalidFixedDepositNft)
			},
		},
		{
			name: "token account index matches exactly",
			run: func() {
				owner := s.prepareNftFixedDeposit()
				principal := sdk.NewInt64Coin("umec", 100_000_000)
				s.FundAcc(owner, sdk.NewCoins(principal))
				for i := 0; i < 11; i++ {
					_, err := s.msgServer.DoFixedDepositNft(s.Ctx, types.NewMsgDoFixedDepositNft(owner.String(), principal, 30, receiptInfo()))
					s.Require().NoError(err)
				}
				deposits, err := s.Keeper().GetFixedDepositByAcct(s.Ctx, "fd-1")
				s.Require().NoError(err)
				s.Require().Len(deposits, 1)
				s.Require().Equal(uint64(1), deposits[0].Id)
				region, err := s.Keeper().FixedDepositByRegion(s.Ctx, &types.QueryFixedDepositByRegionRequest{RegionId: types.MeEarthRegionId})
				s.Require().NoError(err)
				s.Require().Len(region.FixedDeposit, 11)
			},
		},
	}
	for _, test := range tests {
		s.Run(test.name, func() {
			s.SetupTest()
			test.run()
		})
	}
}
