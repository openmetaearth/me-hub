package types

import (
	"regexp"

	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/types/msgservice"
)

const ModuleName = "wupgrade"

// Names are also used as directory names by validator upgrade tooling.
var upgradeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func (p TimeUpgradePlan) Validate() error {
	if !upgradeName.MatchString(p.Name) {
		return sdkerrors.ErrInvalidRequest.Wrap("invalid upgrade name: use 1-128 ASCII letters, digits, '.', '_' or '-', starting with a letter or digit")
	}
	if p.TargetTime.IsZero() || p.TargetTime.UTC().Year() < 1 || p.TargetTime.UTC().Year() > 9999 {
		return sdkerrors.ErrInvalidRequest.Wrap("a valid target_time is required")
	}
	return nil
}

func (m MsgScheduleTimeUpgrade) ValidateBasic() error { return m.Plan.Validate() }

func RegisterInterfaces(registry codectypes.InterfaceRegistry) {
	msgservice.RegisterMsgServiceDesc(registry, &_Msg_serviceDesc)
}
