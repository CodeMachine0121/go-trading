package user

// PasswordChangeRequest carries no user ID (the account comes from the token), and neither field is binding-required so the domain can word each refusal.
type PasswordChangeRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

func (passwordChangeRequest PasswordChangeRequest) ToPasswordChangeDto() PasswordChangeDto {
	return PasswordChangeDto(passwordChangeRequest)
}
