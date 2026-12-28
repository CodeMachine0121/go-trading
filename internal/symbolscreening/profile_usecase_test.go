package symbolscreening

import (
	"context"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

func aProfileWriteNaming(scriptID uint) SymbolScreeningProfileWriteDto {
	return SymbolScreeningProfileWriteDto{Name: "趨勢 V3", StrategyScriptID: scriptID, AggregationInterval: "4h"}
}

func TestSymbolScreeningProfileUseCase_CreateSymbolScreeningProfile(t *testing.T) {
	t.Run("only the essentials are needed, the rest take the defaults", func(t *testing.T) {
		underTest := newSymbolScreeningUnderTest(t, 0)
		underTest.theScriptIsOwned()
		underTest.profileRepository.EXPECT().ExistsName(mock.Anything, screeningAdministratorID, "趨勢 V3", uint(0)).
			Return(false, nil).Once()
		underTest.profileRepository.EXPECT().Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, profile SymbolScreeningProfile) (SymbolScreeningProfile, error) {
				profile.ID = screeningProfileID
				return profile, nil
			}).Once()

		profile, err := underTest.profiles.Create(
			t.Context(), screeningAdministratorID, aProfileWriteNaming(screeningScriptID))

		require.NoError(t, err)
		assert.Equal(t, 730, profile.HistoryDays)
		assert.Equal(t, 3, profile.SegmentCount)
		assert.Equal(t, 6, profile.MinimumTradeCount)
		assert.True(t, decimal.NewFromInt(20_000_000).Equal(profile.MinimumAverageDailyQuoteVolume))
		assert.True(t, decimal.NewFromInt(1).Equal(profile.Leverage))
		assert.True(t, decimal.RequireFromString("0.05").Equal(profile.EntryCostPercentage))
		assert.True(t, decimal.RequireFromString("0.05").Equal(profile.SlippagePercentage))
		assert.Equal(t, "longOnly", profile.TradingMode)
		assert.Empty(t, profile.BaselineSymbols)
	})

	t.Run("someone else's script cannot be found", func(t *testing.T) {
		underTest := newSymbolScreeningUnderTest(t, 0)
		foreignScript := anOwnedContractSignalScript()
		foreignScript.ID, foreignScript.OwnerID = 40, 99
		underTest.strategyScriptRepo.EXPECT().FindByID(mock.Anything, uint(40)).Return(foreignScript, nil).Once()

		_, err := underTest.profiles.Create(t.Context(), screeningAdministratorID, aProfileWriteNaming(40))

		assert.ErrorIs(t, err, strategyscript.ErrStrategyScriptNotFound)
	})

	t.Run("a name already used by another of my profiles", func(t *testing.T) {
		underTest := newSymbolScreeningUnderTest(t, 0)
		underTest.theScriptIsOwned()
		underTest.profileRepository.EXPECT().ExistsName(mock.Anything, screeningAdministratorID, "趨勢 V3", uint(0)).
			Return(true, nil).Once()

		_, err := underTest.profiles.Create(
			t.Context(), screeningAdministratorID, aProfileWriteNaming(screeningScriptID))

		assert.ErrorIs(t, err, ErrSymbolScreeningProfileNameTaken)
	})
}

func TestSymbolScreeningProfileUseCase_ReadAndChangeSymbolScreeningProfile(t *testing.T) {
	t.Run("another administrator's profile cannot be found", func(t *testing.T) {
		underTest := newSymbolScreeningUnderTest(t, 0)
		underTest.profileRepository.EXPECT().FindByOwnerAndID(mock.Anything, screeningAdministratorID, uint(5)).
			Return(SymbolScreeningProfile{}, false, nil).Once()

		_, err := underTest.profiles.Get(t.Context(), screeningAdministratorID, 5)

		assert.ErrorIs(t, err, ErrSymbolScreeningProfileNotFound)
	})

	t.Run("changing the history days keeps the same profile", func(t *testing.T) {
		underTest := newSymbolScreeningUnderTest(t, 0)
		underTest.theScriptIsOwned()
		underTest.profileRepository.EXPECT().FindByOwnerAndID(mock.Anything, screeningAdministratorID, screeningProfileID).
			Return(aStoredScreeningProfile(), true, nil).Once()
		underTest.profileRepository.EXPECT().ExistsName(mock.Anything, screeningAdministratorID, "趨勢 V3", screeningProfileID).
			Return(false, nil).Once()
		underTest.profileRepository.EXPECT().Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, profile SymbolScreeningProfile) (SymbolScreeningProfile, error) {
				return profile, nil
			}).Once()
		writeDto := aProfileWriteNaming(screeningScriptID)
		threeHundredSixtyFive := 365
		writeDto.HistoryDays = &threeHundredSixtyFive

		profile, err := underTest.profiles.Update(
			t.Context(), screeningAdministratorID, screeningProfileID, writeDto)

		require.NoError(t, err)
		assert.Equal(t, screeningProfileID, profile.ID)
		assert.Equal(t, 365, profile.HistoryDays)
	})

	t.Run("a profile a queued run uses cannot be deleted", func(t *testing.T) {
		underTest := newSymbolScreeningUnderTest(t, 0)
		underTest.profileRepository.EXPECT().FindByOwnerAndID(mock.Anything, screeningAdministratorID, screeningProfileID).
			Return(aStoredScreeningProfile(), true, nil).Once()
		underTest.runRepository.EXPECT().CountActiveByProfile(mock.Anything, screeningProfileID).Return(1, nil).Once()

		err := underTest.profiles.Delete(t.Context(), screeningAdministratorID, screeningProfileID)

		assert.ErrorIs(t, err, ErrSymbolScreeningProfileInUse)
	})

	t.Run("a profile whose runs have all ended is deleted", func(t *testing.T) {
		underTest := newSymbolScreeningUnderTest(t, 0)
		underTest.profileRepository.EXPECT().FindByOwnerAndID(mock.Anything, screeningAdministratorID, screeningProfileID).
			Return(aStoredScreeningProfile(), true, nil).Once()
		underTest.runRepository.EXPECT().CountActiveByProfile(mock.Anything, screeningProfileID).Return(0, nil).Once()
		underTest.profileRepository.EXPECT().DeleteOwned(mock.Anything, screeningAdministratorID, screeningProfileID).
			Return(nil).Once()

		assert.NoError(t, underTest.profiles.Delete(t.Context(), screeningAdministratorID, screeningProfileID))
	})
}

func TestSymbolScreeningRunUseCase_SubmitSymbolScreeningRun(t *testing.T) {
	t.Run("the pasted list is tidied and the profile and script are frozen into the queued run", func(t *testing.T) {
		underTest := newSymbolScreeningUnderTest(t, 0)
		underTest.theScriptIsOwned()
		underTest.profileRepository.EXPECT().FindByOwnerAndID(mock.Anything, screeningAdministratorID, screeningProfileID).
			Return(aStoredScreeningProfile(), true, nil).Once()
		underTest.profileRepository.EXPECT().ExistsName(mock.Anything, screeningAdministratorID, "趨勢 V3", screeningProfileID).
			Return(false, nil).Once()
		underTest.runRepository.EXPECT().CountActiveByOwner(mock.Anything, screeningAdministratorID).Return(0, nil).Once()
		savedRun := SymbolScreeningRun{}
		underTest.runRepository.EXPECT().Save(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, run SymbolScreeningRun) (SymbolScreeningRun, error) {
				run.ID = screeningRunID
				savedRun = run
				return run, nil
			}).Once()

		runDto, err := underTest.runs.Submit(t.Context(), screeningAdministratorID,
			SymbolScreeningRunSubmissionDto{ProfileID: screeningProfileID, SymbolList: "xrpusdt, DOGEUSDT，linkusdt"})

		require.NoError(t, err)
		assert.Equal(t, "queued", runDto.Status)
		assert.Equal(t, 3, runDto.CandidateCount)
		symbols := []string{}
		for _, candidate := range savedRun.Candidates {
			symbols = append(symbols, candidate.Symbol)
			assert.Equal(t, "waiting", candidate.Status)
		}
		assert.Equal(t, []string{"XRPUSDT", "DOGEUSDT", "LINKUSDT"}, symbols)
		assert.Equal(t, "the script", savedRun.Snapshot.Script)
		assert.Equal(t, 730, savedRun.Snapshot.HistoryDays)
	})

	t.Run("one run of mine is already queued", func(t *testing.T) {
		underTest := newSymbolScreeningUnderTest(t, 0)
		underTest.theScriptIsOwned()
		underTest.profileRepository.EXPECT().FindByOwnerAndID(mock.Anything, screeningAdministratorID, screeningProfileID).
			Return(aStoredScreeningProfile(), true, nil).Once()
		underTest.profileRepository.EXPECT().ExistsName(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(false, nil).Once()
		underTest.runRepository.EXPECT().CountActiveByOwner(mock.Anything, screeningAdministratorID).Return(1, nil).Once()

		_, err := underTest.runs.Submit(t.Context(), screeningAdministratorID,
			SymbolScreeningRunSubmissionDto{ProfileID: screeningProfileID, SymbolList: "XRPUSDT"})

		assert.ErrorIs(t, err, ErrSymbolScreeningRunAlreadyActive)
	})

	t.Run("nothing left after tidying leaves no run behind", func(t *testing.T) {
		underTest := newSymbolScreeningUnderTest(t, 0)
		underTest.theScriptIsOwned()
		underTest.profileRepository.EXPECT().FindByOwnerAndID(mock.Anything, screeningAdministratorID, screeningProfileID).
			Return(aStoredScreeningProfile(), true, nil).Once()
		underTest.profileRepository.EXPECT().ExistsName(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return(false, nil).Once()

		_, err := underTest.runs.Submit(t.Context(), screeningAdministratorID,
			SymbolScreeningRunSubmissionDto{ProfileID: screeningProfileID, SymbolList: " , ，"})

		require.ErrorIs(t, err, ErrSymbolScreeningValidation)
		assert.Contains(t, err.Error(), "沒有任何標的")
	})

	t.Run("another administrator's profile cannot be found", func(t *testing.T) {
		underTest := newSymbolScreeningUnderTest(t, 0)
		underTest.profileRepository.EXPECT().FindByOwnerAndID(mock.Anything, screeningAdministratorID, uint(5)).
			Return(SymbolScreeningProfile{}, false, nil).Once()

		_, err := underTest.runs.Submit(t.Context(), screeningAdministratorID,
			SymbolScreeningRunSubmissionDto{ProfileID: 5, SymbolList: "XRPUSDT"})

		assert.ErrorIs(t, err, ErrSymbolScreeningProfileNotFound)
	})
}
