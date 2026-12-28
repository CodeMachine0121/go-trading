package symbolscreening

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

type SymbolScreeningProfileUseCase struct {
	profileRepository           ISymbolScreeningProfileRepository
	runRepository               ISymbolScreeningRunRepository
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase
}

func NewSymbolScreeningProfileUseCase(
	profileRepository ISymbolScreeningProfileRepository,
	runRepository ISymbolScreeningRunRepository,
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase,
) *SymbolScreeningProfileUseCase {
	return &SymbolScreeningProfileUseCase{
		profileRepository:           profileRepository,
		runRepository:               runRepository,
		strategyScriptAccessUseCase: strategyScriptAccessUseCase,
	}
}

func (u *SymbolScreeningProfileUseCase) List(
	executionContext context.Context, ownerID uint,
) ([]SymbolScreeningProfileDto, error) {
	profiles, findError := u.profileRepository.ListByOwner(executionContext, ownerID)
	if findError != nil {
		return nil, findError
	}

	profileDtos := make([]SymbolScreeningProfileDto, 0, len(profiles))
	for _, profile := range profiles {
		profileDtos = append(profileDtos, profile.ToDto())
	}

	return profileDtos, nil
}

func (u *SymbolScreeningProfileUseCase) Get(
	executionContext context.Context, ownerID uint, id uint,
) (SymbolScreeningProfileDto, error) {
	profile, findError := u.findOwned(executionContext, ownerID, id)
	if findError != nil {
		return SymbolScreeningProfileDto{}, findError
	}

	return profile.ToDto(), nil
}

func (u *SymbolScreeningProfileUseCase) Create(
	executionContext context.Context, ownerID uint, writeDto SymbolScreeningProfileWriteDto,
) (SymbolScreeningProfileDto, error) {
	profileDomain, _, prepareError := u.acceptedProfile(executionContext, ownerID, writeDto, 0)
	if prepareError != nil {
		return SymbolScreeningProfileDto{}, prepareError
	}

	saved, saveError := u.profileRepository.Save(executionContext, profileDomain.ToEntity())
	if saveError != nil {
		return SymbolScreeningProfileDto{}, saveError
	}

	return saved.ToDto(), nil
}

func (u *SymbolScreeningProfileUseCase) Update(
	executionContext context.Context, ownerID uint, id uint, writeDto SymbolScreeningProfileWriteDto,
) (SymbolScreeningProfileDto, error) {
	stored, findError := u.findOwned(executionContext, ownerID, id)
	if findError != nil {
		return SymbolScreeningProfileDto{}, findError
	}

	profileDomain, _, prepareError := u.acceptedProfile(executionContext, ownerID, writeDto, id)
	if prepareError != nil {
		return SymbolScreeningProfileDto{}, prepareError
	}

	saved, saveError := u.profileRepository.Save(executionContext, profileDomain.Replacing(stored).ToEntity())
	if saveError != nil {
		return SymbolScreeningProfileDto{}, saveError
	}

	return saved.ToDto(), nil
}

func (u *SymbolScreeningProfileUseCase) Delete(
	executionContext context.Context, ownerID uint, id uint,
) error {
	if _, findError := u.findOwned(executionContext, ownerID, id); findError != nil {
		return findError
	}

	activeCount, countError := u.runRepository.CountActiveByProfile(executionContext, id)
	if countError != nil {
		return countError
	}
	if activeCount > 0 {
		return ErrSymbolScreeningProfileInUse
	}

	return u.profileRepository.DeleteOwned(executionContext, ownerID, id)
}

// SnapshotFor freezes the profile and its script as they are now, re-checking the script since it may have changed since the profile was saved.
func (u *SymbolScreeningProfileUseCase) SnapshotFor(
	executionContext context.Context, ownerID uint, id uint,
) (SymbolScreeningSnapshotDto, error) {
	stored, findError := u.findOwned(executionContext, ownerID, id)
	if findError != nil {
		return SymbolScreeningSnapshotDto{}, findError
	}

	profileDomain, runnableScript, prepareError := u.acceptedProfile(
		executionContext, ownerID, stored.ToWriteDto(), id)
	if prepareError != nil {
		return SymbolScreeningSnapshotDto{}, prepareError
	}

	return profileDomain.ToSnapshot(runnableScript), nil
}

// findOwned answers someone else's profile as missing, like one that never existed.
func (u *SymbolScreeningProfileUseCase) findOwned(
	executionContext context.Context, ownerID uint, id uint,
) (SymbolScreeningProfile, error) {
	profile, found, findError := u.profileRepository.FindByOwnerAndID(executionContext, ownerID, id)
	if findError != nil {
		return SymbolScreeningProfile{}, findError
	}
	if !found {
		return SymbolScreeningProfile{}, ErrSymbolScreeningProfileNotFound
	}

	return profile, nil
}

// acceptedProfile validates the figures, the script and the name together, since saving and snapshotting must refuse the same things.
func (u *SymbolScreeningProfileUseCase) acceptedProfile(
	executionContext context.Context, ownerID uint, writeDto SymbolScreeningProfileWriteDto, exceptID uint,
) (SymbolScreeningProfileDomain, strategyscript.RunnableStrategyScriptDto, error) {
	profileDomain, validationError := NewSymbolScreeningProfileDomain(ownerID, writeDto)
	if validationError != nil {
		return SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{}, validationError
	}

	runnableScript, resolveError := u.strategyScriptAccessUseCase.ResolveOwned(
		executionContext, ownerID, writeDto.StrategyScriptID)
	if resolveError != nil {
		return SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{}, resolveError
	}
	if acceptError := profileDomain.AcceptScript(runnableScript); acceptError != nil {
		return SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{}, acceptError
	}

	nameTaken, nameError := u.profileRepository.ExistsName(
		executionContext, ownerID, profileDomain.ToEntity().Name, exceptID)
	if nameError != nil {
		return SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{}, nameError
	}
	if nameTaken {
		return SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{},
			ErrSymbolScreeningProfileNameTaken
	}

	return profileDomain, runnableScript, nil
}

// ListNamesUsingStrategyScript names the screening profiles screening with the script.
func (u *SymbolScreeningProfileUseCase) ListNamesUsingStrategyScript(
	executionContext context.Context, strategyScriptID uint,
) ([]string, error) {
	return u.profileRepository.ListNamesByStrategyScript(executionContext, strategyScriptID)
}
