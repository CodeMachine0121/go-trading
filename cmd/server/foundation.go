package main

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/market"
)

// foundation is what every feature is built on. It belongs to no feature; what a feature needs of another one stands
// beside it in the feature's own Deps.
type foundation struct {
	settings config.ApplicationConfig
	now      func() time.Time
	markets  market.MarketCatalogDomain
	stored   repositories
	outside  proxies
}
