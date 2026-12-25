package user

// UserRegistrationRequest marks no field binding-required so the domain, not the binder, words every refusal.
type UserRegistrationRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// ToRegistrationDto passes both fields on untouched; trimming and password rules belong to the domain.
func (userRegistrationRequest UserRegistrationRequest) ToRegistrationDto() UserRegistrationDto {
	return UserRegistrationDto(userRegistrationRequest)
}
