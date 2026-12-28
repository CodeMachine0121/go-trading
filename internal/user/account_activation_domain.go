package user

import (
	"errors"
	"fmt"
)

// ErrAccountNotActivated is deliberately distinct from ErrAuthenticationRequired, which sends people back to sign in,
// something that cannot help here.
var ErrAccountNotActivated = errors.New("帳號尚未開通，請寄信申請開通")

// AccountNotActivatedError carries the activation instruction to the HTTP layer without it knowing the mailbox setting.
type AccountNotActivatedError struct {
	Instruction AccountActivationInstructionDto
}

func (a AccountNotActivatedError) Error() string {
	return ErrAccountNotActivated.Error()
}

// Is lets callers match with errors.Is while errors.As still reaches the instruction.
func (a AccountNotActivatedError) Is(target error) bool {
	return target == ErrAccountNotActivated
}

// AccountActivationDomain decides whether a person is still waiting for activation and what instruction to give them,
// so callers never branch on the raw flag.
type AccountActivationDomain struct {
	user   User
	policy AccountActivationPolicyVo
}

func NewAccountActivationDomain(
	user User, policy AccountActivationPolicyVo,
) AccountActivationDomain {
	return AccountActivationDomain{user: user, policy: policy}
}

func (a AccountActivationDomain) IsPending() bool {
	return !a.user.IsEnabled
}

// ToUserDto attaches the activation instruction only while the account is pending.
func (a AccountActivationDomain) ToUserDto() UserDto {
	userDto := a.user.ToDto()

	if a.IsPending() {
		instruction := a.instruction()
		userDto.ActivationInstruction = &instruction
	}

	return userDto
}

// NotActivatedError carries the instruction so callers never need to know where requests go.
func (a AccountActivationDomain) NotActivatedError() error {
	return AccountNotActivatedError{Instruction: a.instruction()}
}

// instruction uses the stored (normalised) email in the subject so the inbox reader can match it to the account.
func (a AccountActivationDomain) instruction() AccountActivationInstructionDto {
	return AccountActivationInstructionDto{
		RequestMailbox: a.policy.RequestMailbox,
		Subject: fmt.Sprintf("%s：%s",
			a.policy.SubjectPrefix, a.user.Email),
	}
}
