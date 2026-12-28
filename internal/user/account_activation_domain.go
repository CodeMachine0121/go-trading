package user

import (
	"errors"
	"fmt"
)

// ErrAccountNotActivated is deliberately distinct from ErrAuthenticationRequired, which sends people back to sign in, something that cannot help here.
var ErrAccountNotActivated = errors.New("帳號尚未開通，請寄信申請開通")

// AccountNotActivatedError carries the activation instruction to the HTTP layer without it knowing the mailbox setting.
type AccountNotActivatedError struct {
	Instruction AccountActivationInstructionDto
}

func (accountNotActivatedError AccountNotActivatedError) Error() string {
	return ErrAccountNotActivated.Error()
}

// Is lets callers match with errors.Is while errors.As still reaches the instruction.
func (accountNotActivatedError AccountNotActivatedError) Is(target error) bool {
	return target == ErrAccountNotActivated
}

// AccountActivationDomain decides whether a person is still waiting for activation and what instruction to give them, so callers never branch on the raw flag.
type AccountActivationDomain struct {
	user   User
	policy AccountActivationPolicyVo
}

func NewAccountActivationDomain(
	user User, policy AccountActivationPolicyVo,
) AccountActivationDomain {
	return AccountActivationDomain{user: user, policy: policy}
}

func (accountActivationDomain AccountActivationDomain) IsPending() bool {
	return !accountActivationDomain.user.IsEnabled
}

// ToUserDto attaches the activation instruction only while the account is pending.
func (accountActivationDomain AccountActivationDomain) ToUserDto() UserDto {
	userDto := accountActivationDomain.user.ToDto()

	if accountActivationDomain.IsPending() {
		instruction := accountActivationDomain.instruction()
		userDto.ActivationInstruction = &instruction
	}

	return userDto
}

// NotActivatedError carries the instruction so callers never need to know where requests go.
func (accountActivationDomain AccountActivationDomain) NotActivatedError() error {
	return AccountNotActivatedError{Instruction: accountActivationDomain.instruction()}
}

// instruction uses the stored (normalised) email in the subject so the inbox reader can match it to the account.
func (accountActivationDomain AccountActivationDomain) instruction() AccountActivationInstructionDto {
	return AccountActivationInstructionDto{
		RequestMailbox: accountActivationDomain.policy.RequestMailbox,
		Subject: fmt.Sprintf("%s：%s",
			accountActivationDomain.policy.SubjectPrefix, accountActivationDomain.user.Email),
	}
}
