package main

import (
	"github.com/CodeMachine0121/go-trading/internal/config"
	"github.com/CodeMachine0121/go-trading/internal/infrastructure/marketdata"
)

// venuePacers holds one pacer per venue allowance, shared by every proxy that spends it, because the
// venue counts requests per host rather than per kind of question.
type venuePacers struct {
	crypto marketdata.RequestPacer
	// cryptoContract is separate from spot because the two venues count allowances apart.
	cryptoContract marketdata.RequestPacer
	// cryptoContractStatistics is the venue's separate allowance for position statistics.
	cryptoContractStatistics marketdata.RequestPacer
	// cryptoContractArchive is a separate file host with its own allowance.
	cryptoContractArchive marketdata.RequestPacer
	// cryptoContractTrades keeps gathering footprints from ever spending the allowance candle ingestion needs.
	cryptoContractTrades marketdata.RequestPacer
	taiwanStock          marketdata.RequestPacer
}

func newVenuePacers(applicationConfig config.ApplicationConfig) venuePacers {
	return venuePacers{
		crypto: marketdata.NewRequestPacer(
			applicationConfig.Ingestion.MarketDataRequestsPerMinute),
		cryptoContract: marketdata.NewRequestPacer(
			applicationConfig.ContractIngestion.RequestsPerMinute),
		cryptoContractStatistics: marketdata.NewRequestPacer(
			applicationConfig.ContractIngestion.StatisticsRequestsPerMinute),
		cryptoContractArchive: marketdata.NewRequestPacer(
			applicationConfig.ContractIngestion.PositionStatisticArchiveRequestsPerMinute),
		cryptoContractTrades: marketdata.NewRequestPacer(
			applicationConfig.ContractOrderFlow.LiveRequestsPerMinute),
		taiwanStock: marketdata.NewRequestPacer(
			applicationConfig.TaiwanStock.RequestsPerMinute),
	}
}
