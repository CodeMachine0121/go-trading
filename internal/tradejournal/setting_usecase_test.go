package tradejournal

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const journalOwnerID = uint(7)

var journalMoment = time.Date(2026, 9, 27, 10, 0, 0, 0, time.UTC)

type tradeJournalSettingUseCaseUnderTest struct {
	useCase                       *TradeJournalSettingUseCase
	tradeJournalSettingRepository *MockTradeJournalSettingRepository
	tradeTagRepository            *MockTradeTagRepository
	contractTradeRecordRepository *MockContractTradeRecordRepository
	spotTradeRecordRepository     *MockSpotTradeRecordRepository
}

func newTradeJournalSettingUseCaseUnderTest(t *testing.T) tradeJournalSettingUseCaseUnderTest {
	tradeJournalSettingRepository := NewMockTradeJournalSettingRepository(t)
	tradeTagRepository := NewMockTradeTagRepository(t)
	contractTradeRecordRepository := NewMockContractTradeRecordRepository(t)
	spotTradeRecordRepository := NewMockSpotTradeRecordRepository(t)
	now := func() time.Time { return journalMoment }

	return tradeJournalSettingUseCaseUnderTest{
		useCase: NewTradeJournalSettingUseCase(
			tradeJournalSettingRepository, tradeTagRepository, contractTradeRecordRepository, spotTradeRecordRepository,
			now),
		tradeJournalSettingRepository: tradeJournalSettingRepository,
		tradeTagRepository:            tradeTagRepository,
		contractTradeRecordRepository: contractTradeRecordRepository,
		spotTradeRecordRepository:     spotTradeRecordRepository,
	}
}

func percentage(value string) decimal.NullDecimal {
	return decimal.NullDecimal{Decimal: decimal.RequireFromString(value), Valid: true}
}

var errStorageDown = errors.New("storage down")

func TestTradeJournalSettingUseCaseFeeRates(t *testing.T) {
	t.Run("a person who never set rates gets none", func(t *testing.T) {
		fixture := newTradeJournalSettingUseCaseUnderTest(t)
		fixture.tradeJournalSettingRepository.EXPECT().FindOneByUser(mock.Anything, journalOwnerID).
			Return(TradeJournalSetting{}, false, nil).Once()

		settingDto, err := fixture.useCase.GetSetting(context.Background(), journalOwnerID)

		require.NoError(t, err)
		assert.False(t, settingDto.MakerFeeRate.Valid)
		assert.False(t, settingDto.TakerFeeRate.Valid)
	})

	t.Run("rates are saved for the person", func(t *testing.T) {
		fixture := newTradeJournalSettingUseCaseUnderTest(t)
		fixture.tradeJournalSettingRepository.EXPECT().FindOneByUser(mock.Anything, journalOwnerID).
			Return(TradeJournalSetting{}, false, nil).Once()
		fixture.tradeJournalSettingRepository.EXPECT().SaveFeeRates(mock.Anything, TradeJournalSetting{
			UserID: journalOwnerID, MakerFeeRate: percentage("0.02"), TakerFeeRate: percentage("0.05"),
		}).RunAndReturn(func(_ context.Context, setting TradeJournalSetting) (TradeJournalSetting, error) {
			return setting, nil
		}).Once()

		settingDto, err := fixture.useCase.SaveFeeRates(context.Background(), journalOwnerID,
			TradeJournalSettingWriteDto{MakerFeeRate: percentage("0.02"), TakerFeeRate: percentage("0.05")})

		require.NoError(t, err)
		assert.Equal(t, "0.05", settingDto.TakerFeeRate.Decimal.String())
	})

	t.Run("a negative rate is refused before anything is written", func(t *testing.T) {
		fixture := newTradeJournalSettingUseCaseUnderTest(t)
		fixture.tradeJournalSettingRepository.EXPECT().FindOneByUser(mock.Anything, journalOwnerID).
			Return(TradeJournalSetting{}, false, nil).Once()

		_, err := fixture.useCase.SaveFeeRates(context.Background(), journalOwnerID,
			TradeJournalSettingWriteDto{TakerFeeRate: percentage("-0.01")})

		require.ErrorIs(t, err, ErrTradeJournalSettingValidation)
		assert.Contains(t, err.Error(), "手續費率不得為負")
	})

	t.Run("storage failures come back as they are", func(t *testing.T) {
		fixture := newTradeJournalSettingUseCaseUnderTest(t)
		fixture.tradeJournalSettingRepository.EXPECT().FindOneByUser(mock.Anything, journalOwnerID).
			Return(TradeJournalSetting{}, false, errStorageDown).Times(2)

		_, getError := fixture.useCase.GetSetting(context.Background(), journalOwnerID)
		_, saveError := fixture.useCase.SaveFeeRates(context.Background(), journalOwnerID, TradeJournalSettingWriteDto{})

		require.ErrorIs(t, getError, errStorageDown)
		require.ErrorIs(t, saveError, errStorageDown)
	})

	t.Run("a failed save comes back as it is", func(t *testing.T) {
		fixture := newTradeJournalSettingUseCaseUnderTest(t)
		fixture.tradeJournalSettingRepository.EXPECT().FindOneByUser(mock.Anything, journalOwnerID).
			Return(TradeJournalSetting{}, false, nil).Once()
		fixture.tradeJournalSettingRepository.EXPECT().SaveFeeRates(mock.Anything, mock.Anything).
			Return(TradeJournalSetting{}, errStorageDown).Once()

		_, err := fixture.useCase.SaveFeeRates(context.Background(), journalOwnerID, TradeJournalSettingWriteDto{})

		require.ErrorIs(t, err, errStorageDown)
	})
}

func TestTradeJournalSettingUseCaseListTags(t *testing.T) {
	t.Run("the first listing hands out the five default mistake tags", func(t *testing.T) {
		fixture := newTradeJournalSettingUseCaseUnderTest(t)
		fixture.tradeJournalSettingRepository.EXPECT().FindOneByUser(mock.Anything, journalOwnerID).
			Return(TradeJournalSetting{}, false, nil).Once()
		seeded := []TradeTag{}
		fixture.tradeTagRepository.EXPECT().CreateIfAbsent(mock.Anything, mock.Anything).
			RunAndReturn(func(_ context.Context, tags []TradeTag) error {
				seeded = tags
				return nil
			}).Once()
		fixture.tradeJournalSettingRepository.EXPECT().MarkDefaultMistakeTagsSeeded(mock.Anything, journalOwnerID, journalMoment).Return(nil).Once()
		fixture.tradeTagRepository.EXPECT().FindAllByOwner(mock.Anything, journalOwnerID).
			RunAndReturn(func(context.Context, uint) ([]TradeTag, error) { return seeded, nil }).Once()

		tagDtos, err := fixture.useCase.ListTags(context.Background(), journalOwnerID)

		require.NoError(t, err)
		names := []string{}
		for _, tagDto := range tagDtos {
			names = append(names, tagDto.Name)
			assert.Equal(t, "mistake", tagDto.Kind)
		}
		assert.Equal(t, []string{"追價進場", "移動止損", "提早出場", "部位過大", "報復性交易"}, names)
	})

	t.Run("deleted defaults do not come back", func(t *testing.T) {
		fixture := newTradeJournalSettingUseCaseUnderTest(t)
		seededAt := journalMoment.Add(-time.Hour)
		fixture.tradeJournalSettingRepository.EXPECT().FindOneByUser(mock.Anything, journalOwnerID).
			Return(TradeJournalSetting{DefaultMistakeTagsSeededAt: &seededAt}, true, nil).Once()
		fixture.tradeTagRepository.EXPECT().FindAllByOwner(mock.Anything, journalOwnerID).Return([]TradeTag{}, nil).Once()

		tagDtos, err := fixture.useCase.ListTags(context.Background(), journalOwnerID)

		require.NoError(t, err)
		assert.Empty(t, tagDtos)
	})

	t.Run("each failure along the way comes back", func(t *testing.T) {
		seededAt := journalMoment
		for name, arrange := range map[string]func(fixture tradeJournalSettingUseCaseUnderTest){
			"reading the setting": func(fixture tradeJournalSettingUseCaseUnderTest) {
				fixture.tradeJournalSettingRepository.EXPECT().FindOneByUser(mock.Anything, journalOwnerID).
					Return(TradeJournalSetting{}, false, errStorageDown).Once()
			},
			"seeding": func(fixture tradeJournalSettingUseCaseUnderTest) {
				fixture.tradeJournalSettingRepository.EXPECT().FindOneByUser(mock.Anything, journalOwnerID).
					Return(TradeJournalSetting{}, false, nil).Once()
				fixture.tradeTagRepository.EXPECT().CreateIfAbsent(mock.Anything, mock.Anything).Return(errStorageDown).Once()
			},
			"marking": func(fixture tradeJournalSettingUseCaseUnderTest) {
				fixture.tradeJournalSettingRepository.EXPECT().FindOneByUser(mock.Anything, journalOwnerID).
					Return(TradeJournalSetting{}, false, nil).Once()
				fixture.tradeTagRepository.EXPECT().CreateIfAbsent(mock.Anything, mock.Anything).Return(nil).Once()
				fixture.tradeJournalSettingRepository.EXPECT().MarkDefaultMistakeTagsSeeded(
					mock.Anything, journalOwnerID, journalMoment).Return(errStorageDown).Once()
			},
			"listing": func(fixture tradeJournalSettingUseCaseUnderTest) {
				fixture.tradeJournalSettingRepository.EXPECT().FindOneByUser(mock.Anything, journalOwnerID).
					Return(TradeJournalSetting{DefaultMistakeTagsSeededAt: &seededAt}, true, nil).Once()
				fixture.tradeTagRepository.EXPECT().FindAllByOwner(mock.Anything, journalOwnerID).Return(nil, errStorageDown).Once()
			},
		} {
			t.Run(name, func(t *testing.T) {
				fixture := newTradeJournalSettingUseCaseUnderTest(t)
				arrange(fixture)

				_, err := fixture.useCase.ListTags(context.Background(), journalOwnerID)

				require.ErrorIs(t, err, errStorageDown)
			})
		}
	})
}

func TestTradeJournalSettingUseCaseTags(t *testing.T) {
	ownTag := TradeTag{ID: 5, OwnerID: journalOwnerID, Kind: "mistake", Name: "移動止損"}
	strangersTag := TradeTag{ID: 6, OwnerID: 99, Kind: "setup", Name: "突破"}

	t.Run("a setup tag is created", func(t *testing.T) {
		fixture := newTradeJournalSettingUseCaseUnderTest(t)
		fixture.tradeTagRepository.EXPECT().Create(mock.Anything,
			TradeTag{OwnerID: journalOwnerID, Kind: "setup", Name: "突破"}).
			Return(TradeTag{ID: 8, OwnerID: journalOwnerID, Kind: "setup", Name: "突破"}, nil).Once()

		tagDto, err := fixture.useCase.CreateTag(context.Background(), journalOwnerID,
			TradeTagWriteDto{Kind: "setup", Name: " 突破 "})

		require.NoError(t, err)
		assert.Equal(t, TradeTagDto{ID: 8, Kind: "setup", Name: "突破"}, tagDto)
	})

	t.Run("a nameless tag or a duplicate is refused", func(t *testing.T) {
		fixture := newTradeJournalSettingUseCaseUnderTest(t)
		fixture.tradeTagRepository.EXPECT().Create(mock.Anything, mock.Anything).
			Return(TradeTag{}, ErrTradeTagNameConflict).Once()

		_, blankError := fixture.useCase.CreateTag(context.Background(), journalOwnerID,
			TradeTagWriteDto{Kind: "setup", Name: ""})
		_, duplicateError := fixture.useCase.CreateTag(context.Background(), journalOwnerID,
			TradeTagWriteDto{Kind: "setup", Name: "突破"})

		require.ErrorIs(t, blankError, ErrTradeTagValidation)
		require.ErrorIs(t, duplicateError, ErrTradeTagNameConflict)
	})

	t.Run("a tag is renamed within its kind", func(t *testing.T) {
		fixture := newTradeJournalSettingUseCaseUnderTest(t)
		fixture.tradeTagRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(ownTag, nil).Once()
		fixture.tradeTagRepository.EXPECT().Rename(mock.Anything, uint(5), "放寬止損").
			Return(TradeTag{ID: 5, OwnerID: journalOwnerID, Kind: "mistake", Name: "放寬止損"}, nil).Once()

		tagDto, err := fixture.useCase.RenameTag(context.Background(), journalOwnerID, 5, "放寬止損")

		require.NoError(t, err)
		assert.Equal(t, "放寬止損", tagDto.Name)
	})

	t.Run("renaming refuses a blank name, somebody else's tag and a failed write", func(t *testing.T) {
		fixture := newTradeJournalSettingUseCaseUnderTest(t)
		fixture.tradeTagRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(ownTag, nil).Times(2)
		fixture.tradeTagRepository.EXPECT().FindOne(mock.Anything, uint(6)).Return(strangersTag, nil).Once()
		fixture.tradeTagRepository.EXPECT().Rename(mock.Anything, uint(5), "追價進場").
			Return(TradeTag{}, ErrTradeTagNameConflict).Once()

		_, blankError := fixture.useCase.RenameTag(context.Background(), journalOwnerID, 5, " ")
		_, strangerError := fixture.useCase.RenameTag(context.Background(), journalOwnerID, 6, "回踩")
		_, conflictError := fixture.useCase.RenameTag(context.Background(), journalOwnerID, 5, "追價進場")

		require.ErrorIs(t, blankError, ErrTradeTagValidation)
		require.ErrorIs(t, strangerError, ErrTradeTagNotFound)
		require.ErrorIs(t, conflictError, ErrTradeTagNameConflict)
	})

	t.Run("a tag still carried by trades cannot be deleted", func(t *testing.T) {
		fixture := newTradeJournalSettingUseCaseUnderTest(t)
		fixture.tradeTagRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(ownTag, nil).Once()
		fixture.contractTradeRecordRepository.EXPECT().CountByTag(mock.Anything, uint(5)).Return(int64(4), nil).Once()
		fixture.spotTradeRecordRepository.EXPECT().CountByTag(mock.Anything, uint(5)).Return(int64(0), nil).Once()

		err := fixture.useCase.DeleteTag(context.Background(), journalOwnerID, 5)

		require.ErrorIs(t, err, ErrTradeTagInUse)
		assert.Contains(t, err.Error(), "還有 4 筆交易貼著它，請先從交易上移除或改名")
	})

	t.Run("a tag carried only by a spot trade cannot be deleted either", func(t *testing.T) {
		fixture := newTradeJournalSettingUseCaseUnderTest(t)
		fixture.tradeTagRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(ownTag, nil).Once()
		fixture.contractTradeRecordRepository.EXPECT().CountByTag(mock.Anything, uint(5)).Return(int64(0), nil).Once()
		fixture.spotTradeRecordRepository.EXPECT().CountByTag(mock.Anything, uint(5)).Return(int64(1), nil).Once()

		err := fixture.useCase.DeleteTag(context.Background(), journalOwnerID, 5)

		require.ErrorIs(t, err, ErrTradeTagInUse)
		assert.Contains(t, err.Error(), "還有 1 筆交易貼著它")
	})

	t.Run("a failed spot count stops the delete", func(t *testing.T) {
		fixture := newTradeJournalSettingUseCaseUnderTest(t)
		fixture.tradeTagRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(ownTag, nil).Once()
		fixture.contractTradeRecordRepository.EXPECT().CountByTag(mock.Anything, uint(5)).Return(int64(0), nil).Once()
		fixture.spotTradeRecordRepository.EXPECT().CountByTag(mock.Anything, uint(5)).Return(int64(0), errStorageDown).Once()

		require.ErrorIs(t, fixture.useCase.DeleteTag(context.Background(), journalOwnerID, 5), errStorageDown)
	})

	t.Run("an unused tag is deleted", func(t *testing.T) {
		fixture := newTradeJournalSettingUseCaseUnderTest(t)
		fixture.tradeTagRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(ownTag, nil).Once()
		fixture.contractTradeRecordRepository.EXPECT().CountByTag(mock.Anything, uint(5)).Return(int64(0), nil).Once()
		fixture.spotTradeRecordRepository.EXPECT().CountByTag(mock.Anything, uint(5)).Return(int64(0), nil).Once()
		fixture.tradeTagRepository.EXPECT().Delete(mock.Anything, uint(5)).Return(nil).Once()

		require.NoError(t, fixture.useCase.DeleteTag(context.Background(), journalOwnerID, 5))
	})

	t.Run("deleting refuses somebody else's or a missing tag and reports a failed count", func(t *testing.T) {
		fixture := newTradeJournalSettingUseCaseUnderTest(t)
		fixture.tradeTagRepository.EXPECT().FindOne(mock.Anything, uint(6)).Return(strangersTag, nil).Once()
		fixture.tradeTagRepository.EXPECT().FindOne(mock.Anything, uint(9)).Return(TradeTag{}, TradeTagNotFound(9)).Once()
		fixture.tradeTagRepository.EXPECT().FindOne(mock.Anything, uint(5)).Return(ownTag, nil).Once()
		fixture.contractTradeRecordRepository.EXPECT().CountByTag(mock.Anything, uint(5)).Return(int64(0), errStorageDown).Once()

		require.ErrorIs(t, fixture.useCase.DeleteTag(context.Background(), journalOwnerID, 6), ErrTradeTagNotFound)
		require.ErrorIs(t, fixture.useCase.DeleteTag(context.Background(), journalOwnerID, 9), ErrTradeTagNotFound)
		require.ErrorIs(t, fixture.useCase.DeleteTag(context.Background(), journalOwnerID, 5), errStorageDown)
	})
}
