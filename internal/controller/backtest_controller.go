package controller

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/CodeMachine0121/go-trading/internal/application"
	"github.com/CodeMachine0121/go-trading/internal/controller/models"
	"github.com/CodeMachine0121/go-trading/internal/domain/models/domains"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/user"
	"github.com/CodeMachine0121/go-trading/internal/utilities/wiretypename"
)

type BacktestController struct {
	backtestApplication *application.BacktestApplication
}

func NewBacktestController(backtestApplication *application.BacktestApplication) *BacktestController {
	return &BacktestController{backtestApplication: backtestApplication}
}

func (backtestController *BacktestController) SubmitBacktest(ginContext *gin.Context) {
	var backtestRequest models.BacktestRequest

	if bindError := ginContext.ShouldBindJSON(&backtestRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	runSubjectDomain, subjectError := strategyscript.NewRunSubjectDomain(
		backtestRequest.StrategyScriptID, backtestRequest.Script, "", backtestRequest.ToParameterWriteDtos())
	if subjectError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": subjectError.Error()})
		return
	}

	runDto, err := backtestController.backtestApplication.SubmitBacktest(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), runSubjectDomain,
		backtestRequest.ToRequestDto(), backtestRequest.ParameterSweep.ToDto(),
		backtestRequest.WalkForwardValidation.ToDto(), backtestRequest.Portfolio.ToDto())
	if err != nil {
		backtestController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusAccepted, runDto)
}

func (backtestController *BacktestController) SubmitContractBacktest(ginContext *gin.Context) {
	var contractBacktestRequest models.ContractBacktestRequest

	if bindError := ginContext.ShouldBindJSON(&contractBacktestRequest); bindError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": wiretypename.Keep(bindError, wiretypename.Models).Error()})
		return
	}

	runSubjectDomain, subjectError := strategyscript.NewRunSubjectDomain(
		contractBacktestRequest.StrategyScriptID, contractBacktestRequest.Script, "",
		contractBacktestRequest.ToParameterWriteDtos())
	if subjectError != nil {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": subjectError.Error()})
		return
	}

	runDto, err := backtestController.backtestApplication.SubmitContractBacktest(
		ginContext.Request.Context(), user.CurrentUserID(ginContext), runSubjectDomain,
		contractBacktestRequest.ToRequestDto(), contractBacktestRequest.ParameterSweep.ToDto(),
		contractBacktestRequest.WalkForwardValidation.ToDto())
	if err != nil {
		backtestController.respondWithError(ginContext, err)
		return
	}

	ginContext.JSON(http.StatusAccepted, runDto)
}

// respondWithError answers what can be refused before a run is queued; script failures surface later on the run itself.
func (backtestController *BacktestController) respondWithError(ginContext *gin.Context, err error) {
	// Missing, foreign and unpublished scripts all answer 404 so callers cannot probe which identifiers exist.
	if errors.Is(err, strategyscript.ErrStrategyScriptNotFound) {
		ginContext.JSON(http.StatusNotFound, gin.H{"message": err.Error()})
		return
	}
	if ownerActiveLimit, limitReached := domains.BacktestRunOwnerLimit(err); limitReached {
		ginContext.JSON(http.StatusTooManyRequests, gin.H{
			"message":          err.Error(),
			"ownerActiveLimit": ownerActiveLimit,
		})
		return
	}
	if fieldName, namesField := domains.BacktestFieldName(err); namesField {
		ginContext.JSON(http.StatusBadRequest, gin.H{
			"message": err.Error(),
			"field":   fieldName,
		})
		return
	}
	if errors.Is(err, domains.ErrBacktestValidation) || errors.Is(err, domains.ErrParameterSweepInvalid) ||
		errors.Is(err, domains.ErrWalkForwardValidationInvalid) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}
	if errors.Is(err, strategyscript.ErrStrategyScriptMarketDataKindMismatch) ||
		errors.Is(err, strategyscript.ErrStrategyScriptUsageNotCalculation) ||
		errors.Is(err, strategyscript.ErrStrategyScriptValidation) {
		ginContext.JSON(http.StatusBadRequest, gin.H{"message": err.Error()})
		return
	}

	ginContext.JSON(http.StatusBadGateway, gin.H{"message": err.Error()})
}
