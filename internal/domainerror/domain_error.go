// Package domainerror holds the sentinel errors several features tell apart, so none of them has to know another for
// it.
package domainerror

import "errors"

// ErrSecretSealUnavailable means no sealing key is configured; storing is refused rather than keeping the secret
// unsealed.
var ErrSecretSealUnavailable = errors.New("系統目前無法安全保存機器人金鑰")
