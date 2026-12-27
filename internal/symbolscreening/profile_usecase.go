package symbolscreening

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

type SymbolScreeningProfileService struct {
	profileRepository           ISymbolScreeningProfileRepository
	runRepository               ISymbolScreeningRunRepository
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase
}

func NewSymbolScreeningProfileService(
	profileRepository ISymbolScreeningProfileRepository,
	runRepository ISymbolScreeningRunRepository,
	strategyScriptAccessUseCase *strategyscript.StrategyScriptAccessUseCase,
) *SymbolScreeningProfileService {
	return &SymbolScreeningProfileService{
		profileRepository:           profileRepository,
		runRepository:               runRepository,
		strategyScriptAccessUseCase: strategyScriptAccessUseCase,
	}
}

func (profileService *SymbolScreeningProfileService) List(
	executionContext context.Context, ownerID uint,
) ([]SymbolScreeningProfileDto, error) {
	profiles, findError := profileService.profileRepository.FindAllByOwner(executionContext, ownerID)
	if findError != nil {
		return nil, findError
	}

	profileDtos := make([]SymbolScreeningProfileDto, 0, len(profiles))
	for _, profile := range profiles {
		profileDtos = append(profileDtos, profile.ToDto())
	}

	return profileDtos, nil
}

func (profileService *SymbolScreeningProfileService) Get(
	executionContext context.Context, ownerID uint, id uint,
) (SymbolScreeningProfileDto, error) {
	profile, findError := profileService.findOwned(executionContext, ownerID, id)
	if findError != nil {
		return SymbolScreeningProfileDto{}, findError
	}

	return profile.ToDto(), nil
}

func (profileService *SymbolScreeningProfileService) Create(
	executionContext context.Context, ownerID uint, writeDto SymbolScreeningProfileWriteDto,
) (SymbolScreeningProfileDto, error) {
	profileDomain, _, prepareError := profileService.acceptedProfile(executionContext, ownerID, writeDto, 0)
	if prepareError != nil {
		return SymbolScreeningProfileDto{}, prepareError
	}

	saved, saveError := profileService.profileRepository.Save(executionContext, profileDomain.ToEntity())
	if saveError != nil {
		return SymbolScreeningProfileDto{}, saveError
	}

	return saved.ToDto(), nil
}

func (profileService *SymbolScreeningProfileService) Update(
	executionContext context.Context, ownerID uint, id uint, writeDto SymbolScreeningProfileWriteDto,
) (SymbolScreeningProfileDto, error) {
	stored, findError := profileService.findOwned(executionContext, ownerID, id)
	if findError != nil {
		return SymbolScreeningProfileDto{}, findError
	}

	profileDomain, _, prepareError := profileService.acceptedProfile(executionContext, ownerID, writeDto, id)
	if prepareError != nil {
		return SymbolScreeningProfileDto{}, prepareError
	}

	saved, saveError := profileService.profileRepository.Save(executionContext, profileDomain.Replacing(stored).ToEntity())
	if saveError != nil {
		return SymbolScreeningProfileDto{}, saveError
	}

	return saved.ToDto(), nil
}

func (profileService *SymbolScreeningProfileService) Delete(
	executionContext context.Context, ownerID uint, id uint,
) error {
	if _, findError := profileService.findOwned(executionContext, ownerID, id); findError != nil {
		return findError
	}

	activeCount, countError := profileService.runRepository.CountActiveByProfile(executionContext, id)
	if countError != nil {
		return countError
	}
	if activeCount > 0 {
		return ErrSymbolScreeningProfileInUse
	}

	return profileService.profileRepository.DeleteOwned(executionContext, ownerID, id)
}

// SnapshotFor freezes the profile and its script as they are now, re-checking the script since it may have changed since the profile was saved.
func (profileService *SymbolScreeningProfileService) SnapshotFor(
	executionContext context.Context, ownerID uint, id uint,
) (SymbolScreeningSnapshotDto, error) {
	stored, findError := profileService.findOwned(executionContext, ownerID, id)
	if findError != nil {
		return SymbolScreeningSnapshotDto{}, findError
	}

	profileDomain, runnableScript, prepareError := profileService.acceptedProfile(
		executionContext, ownerID, stored.ToWriteDto(), id)
	if prepareError != nil {
		return SymbolScreeningSnapshotDto{}, prepareError
	}

	return profileDomain.ToSnapshot(runnableScript), nil
}

// findOwned answers someone else's profile as missing, like one that never existed.
func (profileService *SymbolScreeningProfileService) findOwned(
	executionContext context.Context, ownerID uint, id uint,
) (SymbolScreeningProfile, error) {
	profile, found, findError := profileService.profileRepository.FindOneOwned(executionContext, ownerID, id)
	if findError != nil {
		return SymbolScreeningProfile{}, findError
	}
	if !found {
		return SymbolScreeningProfile{}, ErrSymbolScreeningProfileNotFound
	}

	return profile, nil
}

// acceptedProfile validates the figures, the script and the name together, since saving and snapshotting must refuse the same things.
func (profileService *SymbolScreeningProfileService) acceptedProfile(
	executionContext context.Context, ownerID uint, writeDto SymbolScreeningProfileWriteDto, exceptID uint,
) (SymbolScreeningProfileDomain, strategyscript.RunnableStrategyScriptDto, error) {
	profileDomain, validationError := NewSymbolScreeningProfileDomain(ownerID, writeDto)
	if validationError != nil {
		return SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{}, validationError
	}

	runnableScript, resolveError := profileService.strategyScriptAccessUseCase.ResolveOwnedStrategyScript(
		executionContext, ownerID, writeDto.StrategyScriptID)
	if resolveError != nil {
		return SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{}, resolveError
	}
	if acceptError := profileDomain.AcceptScript(runnableScript); acceptError != nil {
		return SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{}, acceptError
	}

	nameTaken, nameError := profileService.profileRepository.ExistsName(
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

// ReadNamesUsingStrategyScript names the screening profiles screening with the script.
func (profileService *SymbolScreeningProfileService) ReadNamesUsingStrategyScript(
	executionContext context.Context, strategyScriptID uint,
) ([]string, error) {
	return profileService.profileRepository.FindNamesByStrategyScript(executionContext, strategyScriptID)
}
