package user

// testActivationPolicy uses a stand-in address: the tests are about the subject being assembled from the setting.
var testActivationPolicy = AccountActivationPolicyVo{
	RequestMailbox: "gatekeeper@example.com",
	SubjectPrefix:  "console access request",
}
