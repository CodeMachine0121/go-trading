package controller_test

import (
	"github.com/CodeMachine0121/go-trading/internal/user"
)

// testActivationPolicy uses a stand-in address: the tests are about the subject being assembled from the setting.
var testActivationPolicy = user.AccountActivationPolicyVo{
	RequestMailbox: "gatekeeper@example.com",
	SubjectPrefix:  "console access request",
}
