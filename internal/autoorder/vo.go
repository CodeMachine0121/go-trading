package autoorder

// ContractAutoOrderOutcomeVo is how a settled auto order ended; an unsettled one is pending.
type ContractAutoOrderOutcomeVo string

const (
	ContractAutoOrderPending ContractAutoOrderOutcomeVo = "pending"
	// ContractAutoOrderFilled did everything it set out to do, possibly with its protection missing.
	ContractAutoOrderFilled ContractAutoOrderOutcomeVo = "filled"
	// ContractAutoOrderPartiallyDone closed the bot's position but could not open the new one.
	ContractAutoOrderPartiallyDone ContractAutoOrderOutcomeVo = "partiallyDone"
	ContractAutoOrderNotPlaced     ContractAutoOrderOutcomeVo = "notPlaced"
	// ContractAutoOrderUnfilled sent its entry order, which filled nothing before it was cancelled.
	ContractAutoOrderUnfilled ContractAutoOrderOutcomeVo = "unfilled"
	// ContractAutoOrderAbandoned was given up before sending: too late, or the owner pulled the brake.
	ContractAutoOrderAbandoned ContractAutoOrderOutcomeVo = "abandoned"
)

// ContractAutoOrderStatusVo is where an auto order is in its queue: waiting, being carried out by one replica, or
// finished.
type ContractAutoOrderStatusVo string

const (
	ContractAutoOrderReady     ContractAutoOrderStatusVo = "ready"
	ContractAutoOrderExecuting ContractAutoOrderStatusVo = "executing"
	ContractAutoOrderSettled   ContractAutoOrderStatusVo = "settled"
)

// AutoOrderSwitchOffVo is which of an owner's bots a refused trading key takes auto order away from; no kinds means all
// of them, and the zero value none.
type AutoOrderSwitchOffVo struct {
	IsNeeded        bool
	MarketDataKinds []string
}

// ContractAutoOrderStepVo is what an auto order does next.
type ContractAutoOrderStepVo string

const (
	ContractAutoOrderStepClose ContractAutoOrderStepVo = "close"
	ContractAutoOrderStepOpen  ContractAutoOrderStepVo = "open"
	// ContractAutoOrderStepFollowEntry waits on an entry order already at the venue until it fills or is withdrawn.
	ContractAutoOrderStepFollowEntry ContractAutoOrderStepVo = "followEntry"
	ContractAutoOrderStepProtect     ContractAutoOrderStepVo = "protect"
	ContractAutoOrderStepSettle      ContractAutoOrderStepVo = "settle"
)
