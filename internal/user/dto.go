package user

// UserDto deliberately has no password or password hash field.
type UserDto struct {
	ID    uint   `json:"id"`
	Email string `json:"email"`
	// IsEnabled is returned on every answer so a pending user can see when they have been let in.
	IsEnabled bool `json:"isEnabled"`
	IsAdmin   bool `json:"isAdmin"`
	// ActivationInstruction is a pointer so it disappears once the user is enabled.
	ActivationInstruction *AccountActivationInstructionDto `json:"activationInstruction,omitempty"`
}

// UserRegistrationDto carries the plaintext password only as far as the domain service that
// hashes it.
type UserRegistrationDto struct {
	Email    string
	Password string
}
