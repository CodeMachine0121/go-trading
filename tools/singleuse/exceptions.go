package main

// exceptionVo is a function or method that may stand although it is used in one place only.
type exceptionVo struct {
	// function is its folder, its type if it is a method, and its name, as the findings write them.
	function string
	reason   string
}

// baseline marks a function that was there before the check. The number of these may only go down, which CI compares
// with the base branch.
const baseline = "stood here on 2026-12-25"

// agreedExceptions are the baseline and those the owner agreed to. A new one needs the owner's word and a reason of its
// own; one that is no longer needed fails the check.
var agreedExceptions = []exceptionVo{
	{function: "cmd/server.registerFeatures", reason: "the composition root: main calls it once, the tests call it to mount the whole program"},
	{function: "internal/infrastructure/postgres.SchemaMigrator.allocateWatchedSymbolCapital", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.clearOwnerlessRows", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.copyMarketplaceDependencies", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.createPartialIndexes", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.dropRetiredColumns", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.dropRetiredIndexes", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.moveBotSymbolsOntoWatchedSymbols", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.moveRulesOntoTradingStrategies", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.moveTradingModesOntoBots", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.prepareForTheMove", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.pushIdentifiersPastEveryBot", reason: baseline},
	{function: "internal/infrastructure/postgres.SchemaMigrator.renameMovedRuleTables", reason: baseline},
}
