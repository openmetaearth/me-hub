package keeper_test

import (
	"encoding/json"
	"strconv"
	"time"

	sdkmath "cosmossdk.io/math"
	"cosmossdk.io/x/nft"
	abci "github.com/cometbft/cometbft/abci/types"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	"github.com/openmetaearth/me-hub/app/apptesting"
	wnftkeeper "github.com/openmetaearth/me-hub/x/wnft/keeper"
	wnfttypes "github.com/openmetaearth/me-hub/x/wnft/types"
	"github.com/openmetaearth/me-hub/x/wstaking/types"
)

func (s *KeeperTestSuite) prepareNftFixedDeposit() sdk.AccAddress {
	s.createGlobalRegion()
	owner := s.TestAccs[0]
	s.InitKyc(owner, "did:nft:depositor", types.MeEarthRegionId)
	s.FundAcc(owner, sdk.NewCoins(sdk.NewInt64Coin("umec", 1_000_000_000)))
	region, found := s.Keeper().GetRegion(s.Ctx, types.MeEarthRegionId)
	s.Require().True(found)
	s.FundAcc(sdk.MustAccAddressFromBech32(region.RegionTreasureAddr), sdk.NewCoins(sdk.NewInt64Coin("umec", 1_000_000_000_000)))
	return owner
}

func receiptInfo() *types.FixedDepositNftInfo {
	return &types.FixedDepositNftInfo{Uri: "ipfs://receipt", UriHash: "user-hash"}
}

func (s *KeeperTestSuite) TestDoFixedDepositNft() {
	tests := []struct {
		name string
		run  func()
	}{
		{
			name: "rejects principal one umec below minimum without writes",
			run: func() {
				owner := s.prepareNftFixedDeposit()
				principal := sdk.NewInt64Coin("umec", 99_999_999)
				balance := s.App.BankKeeper.GetBalance(s.Ctx, owner, principal.Denom)
				id := s.Keeper().GetFixedDepositCount(s.Ctx)

				_, err := s.msgServer.DoFixedDepositNft(s.Ctx, types.NewMsgDoFixedDepositNft(owner.String(), principal, 30, receiptInfo()))
				s.Require().ErrorIs(err, types.ErrDoFixedDeposit)
				s.Require().ErrorContains(err, "at least 1 mec")
				s.Require().Equal(balance, s.App.BankKeeper.GetBalance(s.Ctx, owner, principal.Denom))
				s.Require().Equal(id, s.Keeper().GetFixedDepositCount(s.Ctx))
				_, found := s.Keeper().GetFixedDeposit(s.Ctx, id)
				s.Require().False(found)
				_, found = s.App.WNFTKeeper.GetNFT(s.Ctx, wnfttypes.FixedDepositCertificateClassID, wnfttypes.FixedDepositTokenID(id))
				s.Require().False(found)
			},
		},
		{
			name: "accepts exactly one mec and shares ID sequence",
			run: func() {
				owner := s.prepareNftFixedDeposit()
				principal := sdk.NewInt64Coin("umec", 100_000_000)
				ordinary, err := s.msgServer.DoFixedDeposit(s.Ctx, types.NewMsgDoFixedDeposit(owner.String(), sdk.NewInt64Coin("umec", 1_000_000), 30))
				s.Require().NoError(err)
				created, err := s.msgServer.DoFixedDepositNft(s.Ctx, types.NewMsgDoFixedDepositNft(owner.String(), principal, 30, receiptInfo()))
				s.Require().NoError(err)
				s.Require().Equal(ordinary.Id+1, created.Id)
				s.Require().Equal(wnfttypes.FixedDepositTokenID(created.Id), created.TokenId)
				deposit, found := s.Keeper().GetFixedDeposit(s.Ctx, created.Id)
				s.Require().True(found)
				s.Require().Equal(created.Id, deposit.Id)
				s.Require().Equal(created.TokenId, deposit.Account)
				depositList, err := s.Keeper().GetFixedDepositByAcct(s.Ctx, owner.String())
				s.Require().NoError(err)
				s.Require().Len(depositList, 1)
				s.Require().Equal(ordinary.Id, depositList[0].Id)
			},
		},
		{
			name: "creation event attributes",
			run: func() {
				owner := s.prepareNftFixedDeposit()
				principal := sdk.NewInt64Coin("umec", 100_000_001)
				for _, nftDeposit := range []bool{false, true} {
					s.Ctx = s.Ctx.WithEventManager(sdk.NewEventManager())
					var id uint64
					var tokenID string
					eventType := types.EventTypeDoFixedDeposit
					if nftDeposit {
						created, err := s.msgServer.DoFixedDepositNft(s.Ctx, types.NewMsgDoFixedDepositNft(owner.String(), principal, 30, receiptInfo()))
						s.Require().NoError(err)
						id, tokenID = created.Id, created.TokenId
						eventType = types.EventTypeDoFixedDepositNft
					} else {
						created, err := s.msgServer.DoFixedDeposit(s.Ctx, types.NewMsgDoFixedDeposit(owner.String(), principal, 30))
						s.Require().NoError(err)
						id = created.Id
					}
					deposit, found := s.Keeper().GetFixedDeposit(s.Ctx, id)
					s.Require().True(found)
					region, found := s.Keeper().GetRegion(s.Ctx, types.MeEarthRegionId)
					s.Require().True(found)
					expected := map[string]string{
						types.AttributeKeyId:            strconv.FormatUint(id, 10),
						types.AttributeKeyRegionId:      types.MeEarthRegionId,
						types.AttributeKeyAccount:       owner.String(),
						types.AttributeKeyPrincipalAddr: s.App.AccountKeeper.GetModuleAddress(types.FixedDepositPrincipalPool).String(),
						types.AttributeKeyPrincipal:     principal.String(),
						types.AttributeKeyTreasureAddr:  region.RegionTreasureAddr,
						types.AttributeKeyInterestAddr:  region.DepositInterestAddr,
						types.AttributeKeyInterest:      deposit.Interest.String(),
						types.AttributeKeyStartTime:     deposit.StartTime.String(),
						types.AttributeKeyEndTime:       deposit.EndTime.String(),
						types.AttributeKeyRate:          deposit.Rate.String(),
						types.AttributeKeyTerm:          "30",
					}
					if nftDeposit {
						s.Require().Equal(wnfttypes.FixedDepositTokenID(id), tokenID)
						s.Require().Equal(tokenID, deposit.Account)
						expected[types.AttributeKeyTokenID] = tokenID
					}
					var events []sdk.Event
					for _, event := range s.Ctx.EventManager().Events() {
						if event.Type == types.EventTypeDoFixedDeposit || event.Type == types.EventTypeDoFixedDepositNft {
							events = append(events, event)
						}
					}
					s.Require().Len(events, 1)
					s.Require().Equal(eventType, events[0].Type)
					s.Require().Len(events[0].Attributes, len(expected))
					attributes := make(map[string]string, len(events[0].Attributes))
					for _, attribute := range events[0].Attributes {
						attributes[attribute.Key] = attribute.Value
					}
					s.Require().Equal(expected, attributes)
				}
			},
		},
		{
			name: "mint failure rolls back",
			run: func() {
				owner := s.prepareNftFixedDeposit()
				principal := sdk.NewInt64Coin("umec", 100_000_000)
				id := s.Keeper().GetFixedDepositCount(s.Ctx)
				// Force Mint to fail after the common method has performed the financial writes.
				s.Require().NoError(s.App.WNFTKeeper.Mint(s.Ctx, nft.NFT{ClassId: wnfttypes.FixedDepositCertificateClassID, Id: wnfttypes.FixedDepositTokenID(id)}, owner))
				balance := s.App.BankKeeper.GetBalance(s.Ctx, owner, "umec")
				region, _ := s.Keeper().GetRegion(s.Ctx, types.MeEarthRegionId)
				// BaseApp executes messages in a cache and only commits it on success.
				ctx, _ := s.Ctx.CacheContext()
				_, err := s.msgServer.DoFixedDepositNft(ctx, types.NewMsgDoFixedDepositNft(owner.String(), principal, 30, receiptInfo()))
				s.Require().ErrorIs(err, nft.ErrNFTExists)
				s.Require().Equal(id, s.Keeper().GetFixedDepositCount(s.Ctx))
				s.Require().True(balance.Equal(s.App.BankKeeper.GetBalance(s.Ctx, owner, "umec")))
				nowRegion, _ := s.Keeper().GetRegion(s.Ctx, types.MeEarthRegionId)
				s.Require().Equal(region.FixedDepositAmount, nowRegion.FixedDepositAmount)
				s.Require().NoError(s.App.WNFTKeeper.Burn(s.Ctx, wnfttypes.FixedDepositCertificateClassID, wnfttypes.FixedDepositTokenID(id)))
				created, err := s.msgServer.DoFixedDepositNft(s.Ctx, types.NewMsgDoFixedDepositNft(owner.String(), principal, 30, receiptInfo()))
				s.Require().NoError(err)
				s.Require().Equal(id, created.Id)
				s.Require().Equal(id+1, s.Keeper().GetFixedDepositCount(s.Ctx))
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

func (s *KeeperTestSuite) TestBindFixedDepositNft() {
	tests := []struct {
		name string
		run  func()
	}{
		{
			name: "rejects principal one umec below minimum even with interest",
			run: func() {
				owner := s.prepareNftFixedDeposit()
				principal := sdk.NewInt64Coin("umec", 99_999_999)
				created, err := s.msgServer.DoFixedDeposit(s.Ctx, types.NewMsgDoFixedDeposit(owner.String(), principal, 30))
				s.Require().NoError(err)
				original, found := s.Keeper().GetFixedDeposit(s.Ctx, created.Id)
				s.Require().True(found)
				s.Require().True(original.Principal.Add(original.Interest).Amount.GTE(sdkmath.NewInt(100_000_000)))
				tokenID := wnfttypes.FixedDepositTokenID(created.Id)

				_, err = s.msgServer.BindFixedDepositNft(s.Ctx, types.NewMsgBindFixedDepositNft(owner.String(), created.Id, receiptInfo()))
				s.Require().ErrorIs(err, types.ErrBindFixedDepositNft)
				s.Require().ErrorContains(err, "at least 1 mec")
				deposit, found := s.Keeper().GetFixedDeposit(s.Ctx, created.Id)
				s.Require().True(found)
				s.Require().Equal(original, deposit)
				indexed, err := s.Keeper().GetFixedDepositByAcct(s.Ctx, owner.String())
				s.Require().NoError(err)
				s.Require().Equal([]types.FixedDeposit{original}, indexed)
				indexed, err = s.Keeper().GetFixedDepositByAcct(s.Ctx, tokenID)
				s.Require().NoError(err)
				s.Require().Empty(indexed)
				_, found = s.App.WNFTKeeper.GetNFT(s.Ctx, wnfttypes.FixedDepositCertificateClassID, tokenID)
				s.Require().False(found)
			},
		},
		{
			name: "accepts exactly one mec and preserves terms when configuration changes",
			run: func() {
				owner := s.prepareNftFixedDeposit()
				principal := sdk.NewInt64Coin("umec", 100_000_000)
				created, err := s.msgServer.DoFixedDeposit(s.Ctx, types.NewMsgDoFixedDeposit(owner.String(), principal, 30))
				s.Require().NoError(err)
				original, _ := s.Keeper().GetFixedDeposit(s.Ctx, created.Id)
				region, _ := s.Keeper().GetRegion(s.Ctx, types.MeEarthRegionId)
				balance := s.App.BankKeeper.GetBalance(s.Ctx, owner, "umec")
				cfg, _ := s.Keeper().GetFixedDepositCfg(s.Ctx, types.MeEarthRegionId, 30)
				cfg.Rate = sdkmath.LegacyNewDec(2)
				cfg.Status = types.RegionFixedDepositCfgStatusInactive
				s.Keeper().SetFixedDepositCfg(s.Ctx, cfg)
				bound, err := s.msgServer.BindFixedDepositNft(s.Ctx, types.NewMsgBindFixedDepositNft(owner.String(), created.Id, receiptInfo()))
				s.Require().NoError(err)
				s.Require().Equal("fd-0", bound.TokenId)
				updated, _ := s.Keeper().GetFixedDeposit(s.Ctx, created.Id)
				expected := original
				expected.Account = bound.TokenId
				s.Require().Equal(expected, updated)
				s.Require().True(balance.Equal(s.App.BankKeeper.GetBalance(s.Ctx, owner, "umec")))
				currentRegion, _ := s.Keeper().GetRegion(s.Ctx, types.MeEarthRegionId)
				s.Require().Equal(region.FixedDepositAmount, currentRegion.FixedDepositAmount)
				ordinary, err := s.Keeper().GetFixedDepositByAcct(s.Ctx, owner.String())
				s.Require().NoError(err)
				s.Require().Empty(ordinary)
			},
		},
		{
			name: "rejects non-depositors and repeated binding",
			run: func() {
				owner := s.prepareNftFixedDeposit()
				created, err := s.msgServer.DoFixedDeposit(s.Ctx, types.NewMsgDoFixedDeposit(owner.String(), sdk.NewInt64Coin("umec", 100_000_000), 30))
				s.Require().NoError(err)
				_, err = s.msgServer.BindFixedDepositNft(s.Ctx, types.NewMsgBindFixedDepositNft(s.TestAccs[1].String(), created.Id, receiptInfo()))
				s.Require().ErrorIs(err, sdkerrors.ErrUnauthorized)
				_, err = s.msgServer.BindFixedDepositNft(s.Ctx, types.NewMsgBindFixedDepositNft(owner.String(), created.Id, receiptInfo()))
				s.Require().NoError(err)
				_, err = s.msgServer.BindFixedDepositNft(s.Ctx, types.NewMsgBindFixedDepositNft(owner.String(), created.Id, receiptInfo()))
				s.Require().ErrorIs(err, sdkerrors.ErrUnauthorized)
			},
		},
		{
			name: "rejects binding at maturity",
			run: func() {
				owner := s.prepareNftFixedDeposit()
				created, err := s.msgServer.DoFixedDeposit(s.Ctx, types.NewMsgDoFixedDeposit(owner.String(), sdk.NewInt64Coin("umec", 100_000_000), 30))
				s.Require().NoError(err)
				deposit, _ := s.Keeper().GetFixedDeposit(s.Ctx, created.Id)
				s.Ctx = s.Ctx.WithBlockTime(deposit.EndTime)
				_, err = s.msgServer.BindFixedDepositNft(s.Ctx, types.NewMsgBindFixedDepositNft(owner.String(), created.Id, receiptInfo()))
				s.Require().ErrorIs(err, types.ErrBindFixedDepositNft)
				s.Require().ErrorContains(err, "deposit has already matured")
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

func (s *KeeperTestSuite) TestWithdrawFixedDepositNft() {
	tests := []struct {
		name string
		run  func()
	}{
		{
			name: "current holder redeems and burns the receipt",
			run: func() {
				owner := s.prepareNftFixedDeposit()
				principal := sdk.NewInt64Coin("umec", 100_000_000)
				ordinary, err := s.msgServer.DoFixedDeposit(s.Ctx, types.NewMsgDoFixedDeposit(owner.String(), principal, 30))
				s.Require().NoError(err)
				created, err := s.msgServer.DoFixedDepositNft(s.Ctx, types.NewMsgDoFixedDepositNft(owner.String(), principal, 30, receiptInfo()))
				s.Require().NoError(err)
				s.Require().Equal(ordinary.Id+1, created.Id)
				s.Require().Equal(wnfttypes.FixedDepositTokenID(created.Id), created.TokenId)
				deposit, found := s.Keeper().GetFixedDeposit(s.Ctx, created.Id)
				s.Require().True(found)
				s.Require().Equal(created.Id, deposit.Id)
				s.Require().Equal(created.TokenId, deposit.Account)
				depositList, err := s.Keeper().GetFixedDepositByAcct(s.Ctx, owner.String())
				s.Require().NoError(err)
				s.Require().Len(depositList, 1)
				s.Require().Equal(ordinary.Id, depositList[0].Id)
				receiver := s.TestAccs[1] // No DID or KYC.
				nftServer := wnftkeeper.NewMsgServerImpl(s.App.WNFTKeeper, s.App.WNFTKeeper.Keeper)
				_, err = nftServer.Send(s.Ctx, &wnfttypes.MsgSend{ClassId: wnfttypes.FixedDepositCertificateClassID, Id: created.TokenId, Sender: owner.String(), Receiver: receiver.String()})
				s.Require().NoError(err)
				s.Ctx = s.Ctx.WithBlockTime(deposit.EndTime)
				_, err = s.msgServer.WithdrawFixedDeposit(s.Ctx, types.NewMsgWithdrawFixedDeposit(owner.String(), created.Id))
				s.Require().ErrorIs(err, sdkerrors.ErrUnauthorized)
				before := s.App.BankKeeper.GetBalance(s.Ctx, receiver, principal.Denom)
				s.Ctx = s.Ctx.WithEventManager(sdk.NewEventManager())
				_, err = s.msgServer.WithdrawFixedDeposit(s.Ctx, types.NewMsgWithdrawFixedDeposit(receiver.String(), created.Id))
				s.Require().NoError(err)
				after := s.App.BankKeeper.GetBalance(s.Ctx, receiver, principal.Denom)
				s.Require().True(after.Equal(before.Add(deposit.Principal).Add(deposit.Interest)))
				burnEvent, err := sdk.TypedEventToEvent(&nft.EventBurn{
					ClassId: wnfttypes.FixedDepositCertificateClassID,
					Id:      created.TokenId,
					Owner:   receiver.String(),
				})
				s.Require().NoError(err)
				s.Require().Contains(s.Ctx.EventManager().Events(), burnEvent)
				_, found = s.Keeper().GetFixedDeposit(s.Ctx, created.Id)
				s.Require().False(found)
				indexed, err := s.Keeper().GetFixedDepositByAcct(s.Ctx, created.TokenId)
				s.Require().NoError(err)
				s.Require().Empty(indexed)
				_, found = s.App.WNFTKeeper.GetNFT(s.Ctx, wnfttypes.FixedDepositCertificateClassID, created.TokenId)
				s.Require().False(found)
				s.Require().Empty(s.App.WNFTKeeper.GetOwner(s.Ctx, wnfttypes.FixedDepositCertificateClassID, created.TokenId))
				s.Require().Empty(s.App.WNFTKeeper.GetNFTsOfClassByOwner(s.Ctx, wnfttypes.FixedDepositCertificateClassID, receiver))
				s.Require().Zero(s.App.WNFTKeeper.GetTotalSupply(s.Ctx, wnfttypes.FixedDepositCertificateClassID))
				_, err = s.Keeper().FixedDepositByTokenId(s.Ctx, &types.QueryFixedDepositByTokenIdRequest{TokenId: created.TokenId})
				s.Require().ErrorIs(err, types.ErrInvalidFixedDepositNft)
				s.Require().ErrorContains(err, "NFT not found")
				_, err = nftServer.Send(s.Ctx, &wnfttypes.MsgSend{ClassId: wnfttypes.FixedDepositCertificateClassID, Id: created.TokenId, Sender: receiver.String(), Receiver: owner.String()})
				s.Require().ErrorIs(err, sdkerrors.ErrUnauthorized)
				_, err = s.msgServer.WithdrawFixedDeposit(s.Ctx, types.NewMsgWithdrawFixedDeposit(receiver.String(), created.Id))
				s.Require().ErrorContains(err, types.ErrNoFixedDepositFound.Error())
				s.Require().Equal(uint64(2), s.Keeper().GetFixedDepositCount(s.Ctx))
				s.Require().Equal(uint64(1), s.Keeper().GetFixedDepositCountOfCfg(s.Ctx, types.MeEarthRegionId, 30))
				total, found := s.Keeper().GetFixedDepositTotalAmount(s.Ctx)
				s.Require().True(found)
				s.Require().Equal(principal, total.Amount)
				region, found := s.Keeper().GetRegion(s.Ctx, types.MeEarthRegionId)
				s.Require().True(found)
				s.Require().Equal(principal.Amount, region.FixedDepositAmount)
				_, found = s.Keeper().GetFixedDeposit(s.Ctx, ordinary.Id)
				s.Require().True(found)
			},
		},
		{
			name: "bound deposit remains payable after configuration and identity changes",
			run: func() {
				owner := s.prepareNftFixedDeposit()
				principal := sdk.NewInt64Coin("umec", 100_000_000)
				created, err := s.msgServer.DoFixedDeposit(s.Ctx, types.NewMsgDoFixedDeposit(owner.String(), principal, 30))
				s.Require().NoError(err)
				original, _ := s.Keeper().GetFixedDeposit(s.Ctx, created.Id)
				cfg, _ := s.Keeper().GetFixedDepositCfg(s.Ctx, types.MeEarthRegionId, 30)
				cfg.Rate = sdkmath.LegacyNewDec(2)
				cfg.Status = types.RegionFixedDepositCfgStatusInactive
				s.Keeper().SetFixedDepositCfg(s.Ctx, cfg)
				bound, err := s.msgServer.BindFixedDepositNft(s.Ctx, types.NewMsgBindFixedDepositNft(owner.String(), created.Id, receiptInfo()))
				s.Require().NoError(err)
				// Later identity changes do not alter the NFT's settlement region or address index.
				s.InitKyc(owner, "did:nft:depositor", "usa")
				s.App.KycKeeper.DeleteKYC(s.Ctx, "did:nft:depositor")
				response, err := s.Keeper().FixedDepositByTokenId(s.Ctx, &types.QueryFixedDepositByTokenIdRequest{TokenId: bound.TokenId})
				s.Require().NoError(err)
				s.Require().NotNil(response.FixedDeposit)
				s.Require().Equal(original.Id, response.FixedDeposit.Id)
				s.Require().Equal(uint64(1), s.Keeper().GetFixedDepositCount(s.Ctx))
				s.Ctx = s.Ctx.WithBlockTime(original.EndTime)
				_, err = s.msgServer.WithdrawFixedDeposit(s.Ctx, types.NewMsgWithdrawFixedDeposit(owner.String(), created.Id))
				s.Require().NoError(err)
				currentRegion, _ := s.Keeper().GetRegion(s.Ctx, types.MeEarthRegionId)
				s.Require().True(currentRegion.FixedDepositAmount.IsZero())
				_, found := s.App.WNFTKeeper.GetNFT(s.Ctx, wnfttypes.FixedDepositCertificateClassID, bound.TokenId)
				s.Require().False(found)
				s.Require().Zero(s.App.WNFTKeeper.GetTotalSupply(s.Ctx, wnfttypes.FixedDepositCertificateClassID))
			},
		},
		{
			name: "failed withdrawals roll back",
			run: func() {
				owner := s.prepareNftFixedDeposit()
				principal := sdk.NewInt64Coin("umec", 100_000_000)
				created, err := s.msgServer.DoFixedDepositNft(s.Ctx, types.NewMsgDoFixedDepositNft(owner.String(), principal, 30, receiptInfo()))
				s.Require().NoError(err)
				deposit, _ := s.Keeper().GetFixedDeposit(s.Ctx, created.Id)
				ctx, _ := s.Ctx.CacheContext()
				_, err = s.msgServer.WithdrawFixedDeposit(ctx, types.NewMsgWithdrawFixedDeposit(owner.String(), created.Id))
				s.Require().ErrorContains(err, types.ErrFixedDepositNotExpired.Error())
				s.Ctx = s.Ctx.WithBlockTime(deposit.EndTime)
				// Empty the config counter to force a failure after the transfers were attempted.
				s.Require().NoError(s.Keeper().DecreaseFixedDepositCountOfCfg(s.Ctx, types.MeEarthRegionId, 30))
				balance := s.App.BankKeeper.GetBalance(s.Ctx, owner, "umec")
				ctx, _ = s.Ctx.CacheContext()
				_, err = s.msgServer.WithdrawFixedDeposit(ctx, types.NewMsgWithdrawFixedDeposit(owner.String(), created.Id))
				s.Require().ErrorContains(err, types.ErrFixedDepositCountOfCfgIsZero.Error())
				s.Require().True(balance.Equal(s.App.BankKeeper.GetBalance(s.Ctx, owner, "umec")))
				_, found := s.Keeper().GetFixedDeposit(s.Ctx, created.Id)
				s.Require().True(found)
				response, err := s.Keeper().FixedDepositByTokenId(s.Ctx, &types.QueryFixedDepositByTokenIdRequest{TokenId: created.TokenId})
				s.Require().NoError(err)
				s.Require().NotNil(response.FixedDeposit)
				// The final region-accounting guard must also roll back transfers and the NFT burn.
				s.Require().NoError(s.Keeper().IncreaseFixedDepositCountOfCfg(s.Ctx, types.MeEarthRegionId, 30))
				nowRegion, _ := s.Keeper().GetRegion(s.Ctx, types.MeEarthRegionId)
				nowRegion.FixedDepositAmount = sdkmath.ZeroInt()
				s.Keeper().SetRegion(s.Ctx, nowRegion)
				ctx, _ = s.Ctx.CacheContext()
				_, err = s.msgServer.WithdrawFixedDeposit(ctx, types.NewMsgWithdrawFixedDeposit(owner.String(), created.Id))
				s.Require().ErrorContains(err, "less than zero")
				// The burn took place in the failed transaction's cache only.
				_, found = s.App.WNFTKeeper.GetNFT(ctx, wnfttypes.FixedDepositCertificateClassID, created.TokenId)
				s.Require().False(found)
				s.Require().Equal(uint64(1), s.App.WNFTKeeper.GetTotalSupply(s.Ctx, wnfttypes.FixedDepositCertificateClassID))
				s.Require().Equal(owner, s.App.WNFTKeeper.GetOwner(s.Ctx, wnfttypes.FixedDepositCertificateClassID, created.TokenId))
				s.Require().Len(s.App.WNFTKeeper.GetNFTsOfClassByOwner(s.Ctx, wnfttypes.FixedDepositCertificateClassID, owner), 1)
				s.Require().Equal(uint64(1), s.Keeper().GetFixedDepositCountOfCfg(s.Ctx, types.MeEarthRegionId, 30))
				s.Require().True(balance.Equal(s.App.BankKeeper.GetBalance(s.Ctx, owner, "umec")))
				_, found = s.Keeper().GetFixedDeposit(s.Ctx, created.Id)
				s.Require().True(found)
				response, err = s.Keeper().FixedDepositByTokenId(s.Ctx, &types.QueryFixedDepositByTokenIdRequest{TokenId: created.TokenId})
				s.Require().NoError(err)
				s.Require().NotNil(response.FixedDeposit)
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
				s.Ctx = s.Ctx.WithBlockTime(s.Ctx.BlockTime().Add(31 * 24 * time.Hour))
				_, err = s.msgServer.WithdrawFixedDeposit(s.Ctx, types.NewMsgWithdrawFixedDeposit(owner.String(), created.Id))
				s.Require().ErrorIs(err, types.ErrInvalidFixedDepositNft)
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

func (s *KeeperTestSuite) TestFixedDepositNftKycMigrationIsolation() {
	owner := s.prepareNftFixedDeposit()
	s.createUsaRegion()
	usa, _ := s.Keeper().GetRegion(s.Ctx, "usa")
	s.FundAcc(sdk.MustAccAddressFromBech32(usa.RegionTreasureAddr), sdk.NewCoins(sdk.NewInt64Coin("umec", 1_000_000_000_000)))
	s.Require().NoError(s.Keeper().KycReward(s.Ctx, owner, types.MeEarthRegionId, s.Dao.GlobalDao))
	principal := sdk.NewInt64Coin("umec", 100_000_000)
	ordinary, err := s.msgServer.DoFixedDeposit(s.Ctx, types.NewMsgDoFixedDeposit(owner.String(), principal, 30))
	s.Require().NoError(err)
	boundOrder, err := s.msgServer.DoFixedDeposit(s.Ctx, types.NewMsgDoFixedDeposit(owner.String(), principal, 30))
	s.Require().NoError(err)
	_, err = s.msgServer.BindFixedDepositNft(s.Ctx, types.NewMsgBindFixedDepositNft(owner.String(), boundOrder.Id, receiptInfo()))
	s.Require().NoError(err)
	created, err := s.msgServer.DoFixedDepositNft(s.Ctx, types.NewMsgDoFixedDepositNft(owner.String(), principal, 30, receiptInfo()))
	s.Require().NoError(err)
	global, _ := s.Keeper().GetRegion(s.Ctx, types.MeEarthRegionId)
	interestBefore := s.App.BankKeeper.GetBalance(s.Ctx, sdk.MustAccAddressFromBech32(global.DepositInterestAddr), "umec")
	ordinaryDeposit, _ := s.Keeper().GetFixedDeposit(s.Ctx, ordinary.Id)
	s.Require().NoError(s.Keeper().TransferKycRegion(s.Ctx, owner, s.Dao.GlobalDao, types.MeEarthRegionId, "usa"))
	s.InitKyc(owner, "did:nft:depositor", "usa")
	global, _ = s.Keeper().GetRegion(s.Ctx, types.MeEarthRegionId)
	usa, _ = s.Keeper().GetRegion(s.Ctx, "usa")
	s.Require().Equal(principal.Amount.MulRaw(2), global.FixedDepositAmount)
	s.Require().Equal(principal.Amount, usa.FixedDepositAmount)
	s.Require().Equal(uint64(2), s.Keeper().GetFixedDepositCountOfCfg(s.Ctx, global.RegionId, 30))
	s.Require().Equal(uint64(1), s.Keeper().GetFixedDepositCountOfCfg(s.Ctx, usa.RegionId, 30))
	expectedInterest := interestBefore.Sub(ordinaryDeposit.Interest)
	s.Require().True(expectedInterest.Equal(s.App.BankKeeper.GetBalance(s.Ctx, sdk.MustAccAddressFromBech32(global.DepositInterestAddr), "umec")))
	// Ordinary deposits still block KYC revocation; NFT deposits do not.
	s.Require().ErrorContains(s.Keeper().RemoveKycReward(s.Ctx, owner, "usa"), "have fixed deposit")
	_, err = s.msgServer.BindFixedDepositNft(s.Ctx, types.NewMsgBindFixedDepositNft(owner.String(), ordinary.Id, receiptInfo()))
	s.Require().NoError(err)
	s.Require().NoError(s.Keeper().RemoveKycReward(s.Ctx, owner, "usa"))
	s.App.KycKeeper.DeleteKYC(s.Ctx, "did:nft:depositor")
	s.Ctx = s.Ctx.WithBlockTime(ordinaryDeposit.EndTime)
	for _, id := range []uint64{ordinary.Id, boundOrder.Id, created.Id} {
		_, err = s.msgServer.WithdrawFixedDeposit(s.Ctx, types.NewMsgWithdrawFixedDeposit(owner.String(), id))
		s.Require().NoError(err)
	}
	global, _ = s.Keeper().GetRegion(s.Ctx, types.MeEarthRegionId)
	usa, _ = s.Keeper().GetRegion(s.Ctx, "usa")
	s.Require().True(global.FixedDepositAmount.IsZero())
	s.Require().True(usa.FixedDepositAmount.IsZero())
}

func (s *KeeperTestSuite) TestFixedDepositNftGenesisRoundTrip() {
	owner := s.prepareNftFixedDeposit()
	principal := sdk.NewInt64Coin("umec", 100_000_000)
	active, err := s.msgServer.DoFixedDepositNft(s.Ctx, types.NewMsgDoFixedDepositNft(owner.String(), principal, 30, receiptInfo()))
	s.Require().NoError(err)
	redeemed, err := s.msgServer.DoFixedDepositNft(s.Ctx, types.NewMsgDoFixedDepositNft(owner.String(), principal, 30, receiptInfo()))
	s.Require().NoError(err)
	deposit, _ := s.Keeper().GetFixedDeposit(s.Ctx, redeemed.Id)
	s.Ctx = s.Ctx.WithBlockTime(deposit.EndTime)
	_, err = s.msgServer.WithdrawFixedDeposit(s.Ctx, types.NewMsgWithdrawFixedDeposit(owner.String(), redeemed.Id))
	s.Require().NoError(err)
	nftServer := wnftkeeper.NewMsgServerImpl(s.App.WNFTKeeper, s.App.WNFTKeeper.Keeper)
	_, err = nftServer.Send(s.Ctx, &wnfttypes.MsgSend{ClassId: wnfttypes.FixedDepositCertificateClassID, Id: active.TokenId, Sender: owner.String(), Receiver: s.TestAccs[1].String()})
	s.Require().NoError(err)

	// Export the NFT and staking state with their underlying accounts and balances.
	// Other modules retain defaults, keeping this focused on the new association.
	imported, genesis := apptesting.SetupTestingApp()
	exported, err := s.App.ModuleManager().ExportGenesisForModules(s.Ctx, s.App.AppCodec(), []string{
		authtypes.ModuleName, banktypes.ModuleName, stakingtypes.ModuleName, nft.ModuleName,
	})
	s.Require().NoError(err)
	for moduleName, state := range exported {
		genesis[moduleName] = state
	}
	stateBytes, err := json.Marshal(genesis)
	s.Require().NoError(err)
	_, err = imported.InitChain(&abci.RequestInitChain{
		ChainId: apptesting.TestChainID, AppStateBytes: stateBytes,
		ConsensusParams: apptesting.DefaultConsensusParams, Time: s.Ctx.BlockTime(),
	})
	s.Require().NoError(err)
	ctx := imported.NewContext(false).WithBlockTime(s.Ctx.BlockTime())
	activeReceipt, err := imported.StakingKeeper.FixedDepositByTokenId(ctx, &types.QueryFixedDepositByTokenIdRequest{TokenId: active.TokenId})
	s.Require().NoError(err)
	s.Require().NotNil(activeReceipt.FixedDeposit)
	s.Require().Equal(s.TestAccs[1].String(), activeReceipt.Owner)
	_, err = imported.StakingKeeper.FixedDepositByTokenId(ctx, &types.QueryFixedDepositByTokenIdRequest{TokenId: redeemed.TokenId})
	s.Require().ErrorIs(err, types.ErrInvalidFixedDepositNft)
	s.Require().ErrorContains(err, "NFT not found")
	_, found := imported.WNFTKeeper.GetNFT(ctx, wnfttypes.FixedDepositCertificateClassID, redeemed.TokenId)
	s.Require().False(found)
	_, found = imported.StakingKeeper.GetFixedDeposit(ctx, redeemed.Id)
	s.Require().False(found)
	depositList, err := imported.StakingKeeper.GetFixedDepositByAcct(ctx, owner.String())
	s.Require().NoError(err)
	s.Require().Empty(depositList)
	s.Require().Equal(uint64(2), imported.StakingKeeper.GetFixedDepositCount(ctx))
	s.Require().Equal(uint64(1), imported.WNFTKeeper.GetTotalSupply(ctx, wnfttypes.FixedDepositCertificateClassID))
	jsonReceipt, err := imported.AppCodec().MarshalJSON(activeReceipt)
	s.Require().NoError(err)
	s.Require().Contains(string(jsonReceipt), "/metaearth.wnft.FixedDepositNftData")
	s.Require().NotContains(string(jsonReceipt), `"status"`)
}
