package user

// SessionRenewalRequest serves both renewing and ending a session, since both take the same renewal proof.
type SessionRenewalRequest struct {
	RefreshToken string `json:"refreshToken"`
}

func (s SessionRenewalRequest) ToRenewalDto() SessionRenewalDto {
	return SessionRenewalDto{RefreshToken: s.RefreshToken}
}
