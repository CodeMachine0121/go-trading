package dto_test

import (
	"time"

	"github.com/CodeMachine0121/go-trading/internal/chartdrawing"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
)

func storedScreeningAndDrawingSamples() []storedSample {
	return []storedSample{
		{fileName: "screening_snapshot.json", value: symbolscreening.SymbolScreeningSnapshotDto{
			ProfileName: "trend", StrategyScriptID: 108, Script: "// a screening script", ResultType: "signal",
			Parameters: sampleParameters(), ParameterValues: sampleParameterValues(),
			AggregationInterval: "4h", TradingMode: "longOnly", Leverage: sampleAmount("2"),
			EntryCostPercentage: sampleAmount("0.05"), SlippagePercentage: sampleAmount("0.02"),
			HistoryDays: 730, SegmentCount: 3, MinimumTradeCount: 6,
			MinimumAverageDailyQuoteVolume: sampleAmount("20000000"), BaselineSymbols: []string{"BTCUSDT", "ETHUSDT"},
		}},
		{fileName: "screening_findings.json", value: symbolscreening.SymbolScreeningFindingsDto{
			HistoryDays: pointerTo(730), AverageDailyQuoteVolume: pointerTo(sampleAmount("35000000.5")),
			Segments: []symbolscreening.SymbolScreeningSegmentFindingDto{{
				StartTime: sampleTime(time.January, 1), EndTime: sampleTime(time.June, 30), ReturnRate: 0.15,
				MaximumDrawdown: 0.08, ClosedTradeCount: 12, LiquidationCount: 1,
			}},
			ReturnWithoutBestSegment: pointerTo(0.04),
			Contribution: &symbolscreening.SymbolScreeningContributionDto{
				InMarketShare: 0.4, OverlapShare: 0.25, BaselineLongestGapDays: 60, CombinedLongestGapDays: 45,
				GapReductionDays: 15,
			},
		}},
		{fileName: "screening_parameter_values.json", value: sampleParameterValues()},
		{fileName: "chart_drawings.json", value: []chartdrawing.ChartDrawingDto{
			{
				ID: 7, Kind: "trendLine", Anchors: []chartdrawing.ChartDrawingAnchorDto{
					{OpenTime: sampleTime(time.January, 1), Price: sampleAmount("100.5")},
					{OpenTime: sampleTime(time.January, 9), Price: sampleAmount("120")},
				},
				Color: "#ff8800", LineWidth: 2, LineStyle: "dashed", Locked: true, Visible: true, Source: "assistant",
				AssistantConversationID: pointerTo(uint(31)), AssistantTurnID: pointerTo(uint(32)),
			},
			{
				ID: 8, Kind: "horizontalLine", Anchors: []chartdrawing.ChartDrawingAnchorDto{
					{OpenTime: sampleTime(time.January, 1), Price: sampleAmount("90")},
				},
				Color: "#0088ff", LineWidth: 1, LineStyle: "solid", Source: "user",
			},
		}},
	}
}
