package main

import (
	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/clock"
)

// foundation is what every feature is built on. It belongs to no feature; what a feature needs of another one stands
// beside it in the feature's own Deps.
type foundation struct {
	settings config.ApplicationConfig
	clock    *clock.SystemClockProxy
	markets  domains.MarketCatalogDomain
	stored   repositories
	outside  proxies
}
