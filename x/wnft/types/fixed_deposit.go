package types

import (
	"fmt"
	"strconv"
	"strings"

	"cosmossdk.io/x/nft"
)

const (
	FixedDepositCertificateClassID = "fixed-deposit-certificate"
	FixedDepositTokenPrefix        = "fd-"
	FixedDepositNftUnredeemed      = FixedDepositNftStatus_UNREDEEMED
	FixedDepositNftRedeemed        = FixedDepositNftStatus_REDEEMED
)

func FixedDepositCertificateClass() nft.Class {
	return nft.Class{
		Id:          FixedDepositCertificateClassID,
		Name:        "Fixed Deposit Certificate",
		Symbol:      "FDC",
		Description: "Transferable certificate for the principal and interest of a fixed deposit.",
	}
}

func FixedDepositTokenID(depositID uint64) string {
	return FixedDepositTokenPrefix + strconv.FormatUint(depositID, 10)
}

func ParseFixedDepositTokenID(tokenID string) (uint64, error) {
	if !strings.HasPrefix(tokenID, FixedDepositTokenPrefix) {
		return 0, fmt.Errorf("invalid fixed deposit token id %q", tokenID)
	}
	id, err := strconv.ParseUint(strings.TrimPrefix(tokenID, FixedDepositTokenPrefix), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid fixed deposit token id %q", tokenID)
	}
	return id, nil
}
