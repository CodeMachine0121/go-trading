package persistence

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
)

type SymbolScreeningProfileRepository struct {
	database ambientTransactionDatabase
}

func NewSymbolScreeningProfileRepository(database *gorm.DB) *SymbolScreeningProfileRepository {
	return &SymbolScreeningProfileRepository{database: ambientTransactionDatabase{root: database}}
}

func (profileRepository *SymbolScreeningProfileRepository) Save(
	executionContext context.Context, profile symbolscreening.SymbolScreeningProfile,
) (symbolscreening.SymbolScreeningProfile, error) {
	saved := profileRepository.database.within(executionContext).Omit("Owner").Save(&profile)
	postgresError, isPostgresError := errors.AsType[*pgconn.PgError](saved.Error)
	if isPostgresError && postgresError.Code == uniqueViolationCode {
		return symbolscreening.SymbolScreeningProfile{}, symbolscreening.ErrSymbolScreeningProfileNameTaken
	}
	if saved.Error != nil {
		return symbolscreening.SymbolScreeningProfile{}, fmt.Errorf("save symbol screening profile: %w", saved.Error)
	}

	return profile, nil
}

func (profileRepository *SymbolScreeningProfileRepository) FindOneOwned(
	executionContext context.Context, ownerID uint, id uint,
) (symbolscreening.SymbolScreeningProfile, bool, error) {
	profile := symbolscreening.SymbolScreeningProfile{}
	found := profileRepository.database.within(executionContext).
		Where(clause.Eq{Column: "id", Value: id}).
		Where(clause.Eq{Column: "owner_id", Value: ownerID}).
		First(&profile)
	if errors.Is(found.Error, gorm.ErrRecordNotFound) {
		return symbolscreening.SymbolScreeningProfile{}, false, nil
	}
	if found.Error != nil {
		return symbolscreening.SymbolScreeningProfile{}, false, fmt.Errorf("find symbol screening profile: %w", found.Error)
	}

	return profile, true, nil
}

func (profileRepository *SymbolScreeningProfileRepository) FindAllByOwner(
	executionContext context.Context, ownerID uint,
) ([]symbolscreening.SymbolScreeningProfile, error) {
	profiles := []symbolscreening.SymbolScreeningProfile{}
	listed := profileRepository.database.within(executionContext).
		Where(clause.Eq{Column: "owner_id", Value: ownerID}).
		Order("id ASC").
		Find(&profiles)
	if listed.Error != nil {
		return nil, fmt.Errorf("list symbol screening profiles: %w", listed.Error)
	}

	return profiles, nil
}

func (profileRepository *SymbolScreeningProfileRepository) ExistsName(
	executionContext context.Context, ownerID uint, name string, exceptID uint,
) (bool, error) {
	matchingCount := int64(0)
	counted := profileRepository.database.within(executionContext).
		Model(&symbolscreening.SymbolScreeningProfile{}).
		Where(clause.Eq{Column: "owner_id", Value: ownerID}).
		Where(clause.Eq{Column: "name", Value: name}).
		Where(clause.Neq{Column: "id", Value: exceptID}).
		Count(&matchingCount)
	if counted.Error != nil {
		return false, fmt.Errorf("count symbol screening profile names: %w", counted.Error)
	}

	return matchingCount > 0, nil
}

func (profileRepository *SymbolScreeningProfileRepository) DeleteOwned(
	executionContext context.Context, ownerID uint, id uint,
) error {
	deleted := profileRepository.database.within(executionContext).
		Where(clause.Eq{Column: "id", Value: id}).
		Where(clause.Eq{Column: "owner_id", Value: ownerID}).
		Delete(&symbolscreening.SymbolScreeningProfile{})
	if deleted.Error != nil {
		return fmt.Errorf("delete symbol screening profile: %w", deleted.Error)
	}

	return nil
}

func (profileRepository *SymbolScreeningProfileRepository) FindNamesByStrategyScript(
	executionContext context.Context, strategyScriptID uint,
) ([]string, error) {
	names := []string{}
	listed := profileRepository.database.within(executionContext).
		Model(&symbolscreening.SymbolScreeningProfile{}).
		Where(clause.Eq{Column: "strategy_script_id", Value: strategyScriptID}).
		Order("name ASC").
		Pluck("name", &names)
	if listed.Error != nil {
		return nil, fmt.Errorf("name symbol screening profiles using strategy script: %w", listed.Error)
	}

	return names, nil
}
