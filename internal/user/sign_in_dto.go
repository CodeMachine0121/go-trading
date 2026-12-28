package user

// SignInDto is kept separate from UserRegistrationDto because the two are validated by
// different rules.
type SignInDto struct {
	Email    string
	Password string
}

// PasswordChangeDto has no user field because the user always comes from the request's credentials.
type PasswordChangeDto struct {
	CurrentPassword string
	NewPassword     string
}
