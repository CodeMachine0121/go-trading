package user

// SignInRequest is kept separate from UserRegistrationRequest despite identical fields because they are judged by different rules.
type SignInRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (signInRequest SignInRequest) ToSignInDto() SignInDto {
	return SignInDto(signInRequest)
}
