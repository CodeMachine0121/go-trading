package main

import (
	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/venuehttp"
)

// venuePacers holds one pacer per venue allowance, shared by every proxy that spends it, because the
// venue counts requests per host rather than per kind of question.
type venuePacers struct {
	crypto venuehttp.RequestPacer
	// cryptoContract is separate from spot because the two venues count allowances apart.
	cryptoContract venuehttp.RequestPacer
	// cryptoContractStatistics is the venue's separate allowance for position statistics.
	cryptoContractStatistics venuehttp.RequestPacer
	// cryptoContractArchive is a separate file host with its own allowance.
	cryptoContractArchive venuehttp.RequestPacer
	// cryptoContractTrades keeps gathering footprints from ever spending the allowance candle ingestion needs.
	cryptoContractTrades venuehttp.RequestPacer
	taiwanStock          venuehttp.RequestPacer
}

func newVenuePacers(applicationConfig config.ApplicationConfig) venuePacers {
	return venuePacers{
		crypto: venuehttp.NewRequestPacer(
			applicationConfig.Ingestion.MarketDataRequestsPerMinute),
		cryptoContract: venuehttp.NewRequestPacer(
			applicationConfig.ContractIngestion.RequestsPerMinute),
		cryptoContractStatistics: venuehttp.NewRequestPacer(
			applicationConfig.ContractIngestion.StatisticsRequestsPerMinute),
		cryptoContractArchive: venuehttp.NewRequestPacer(
			applicationConfig.ContractIngestion.PositionStatisticArchiveRequestsPerMinute),
		cryptoContractTrades: venuehttp.NewRequestPacer(
			applicationConfig.ContractOrderFlow.LiveRequestsPerMinute),
		taiwanStock: venuehttp.NewRequestPacer(
			applicationConfig.TaiwanStock.RequestsPerMinute),
	}
}
