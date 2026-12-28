package telegramdelivery

// TestMessageRequest carries only the message; the bot and chat come from the stored setting so a bot token has no
// second way in.
type TestMessageRequest struct {
	Message string `json:"message"`
}

func (t TestMessageRequest) ToTestMessageDto() TestMessageDto {
	return TestMessageDto(t)
}
