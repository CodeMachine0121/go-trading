package user

// SignInRequest is kept separate from UserRegistrationRequest despite identical fields because they are judged by different rules.
type SignInRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (signInRequest SignInRequest) ToSignInDto() SignInDto {
	return SignInDto(signInRequest)
}

// PasswordChangeRequest carries no user ID (the account comes from the token), and neither field is binding-required so the domain can word each refusal.
type PasswordChangeRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

func (passwordChangeRequest PasswordChangeRequest) ToPasswordChangeDto() PasswordChangeDto {
	return PasswordChangeDto(passwordChangeRequest)
}
