package entities

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/domain/models/dto"
)

// User is one account; the password itself is never stored, only a salted irreversible proof.
type User struct {
	ID uint `gorm:"column:id;primaryKey"`
	// Email is stored trimmed and lowercased (see EmailDomain), so the unique index covers the one spelling ever compared.
	Email         string `gorm:"column:email;size:320;not null;uniqueIndex:idx_users_email"`
	PasswordProof string `gorm:"column:password_proof;size:255;not null"`
	// IsEnabled defaults to false and nothing in the system writes it, so users cannot let themselves in; activation happens outside.
	IsEnabled bool `gorm:"column:is_enabled;not null;default:false"`
	// IsAdmin is granted outside the system like activation, so nobody can promote themselves.
	IsAdmin bool `gorm:"column:is_admin;not null;default:false"`
	// FailedSignInCount counts consecutive wrong passwords for lockout.
	FailedSignInCount int `gorm:"column:failed_sign_in_count;not null;default:0"`
	// LockedUntil is nil when never locked, distinct from a lock that has already passed.
	LockedUntil *time.Time `gorm:"column:locked_until;type:timestamptz"`
	CreatedAt   time.Time  `gorm:"column:created_at;type:timestamptz;not null"`
	UpdatedAt   time.Time  `gorm:"column:updated_at;type:timestamptz;not null"`
	// Sessions cascade so a deleted user has no sessions.
	Sessions []Session `gorm:"foreignKey:UserID;constraint:fk_Users_sessions,OnDelete:CASCADE"`
	// TelegramDelivery cascades so a bot key never outlives its owner.
	TelegramDelivery            *TelegramDelivery            `gorm:"foreignKey:UserID;constraint:fk_Users_telegram_delivery,OnDelete:CASCADE"`
	BinanceTradingKey           *BinanceTradingKey           `gorm:"foreignKey:UserID;constraint:fk_Users_binance_trading_key,OnDelete:CASCADE"`
	ConnectorAuthorizationCodes []ConnectorAuthorizationCode `gorm:"foreignKey:UserID;constraint:fk_Users_connector_authorization_codes,OnDelete:CASCADE"`
	BacktestRuns                []BacktestRun                `gorm:"foreignKey:OwnerID;constraint:fk_Users_backtest_runs,OnDelete:CASCADE"`
}

func (user User) TableName() string {
	return "Users"
}

// ToDto cannot leak the password proof because UserDto has no field for it; the activation instruction is added by AccountActivationDomain.
func (user User) ToDto() dto.UserDto {
	return dto.UserDto{
		ID:        user.ID,
		Email:     user.Email,
		IsEnabled: user.IsEnabled,
		IsAdmin:   user.IsAdmin,
	}
}
