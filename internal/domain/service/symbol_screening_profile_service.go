package service

import (
	"context"

	domaininterface "github.com/CodeMachine0121/go-trading/internal/domain/interface"
	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
	"github.com/CodeMachine0121/go-trading/internal/symbolscreening"
)

type SymbolScreeningProfileService struct {
	profileRepository     domaininterface.ISymbolScreeningProfileRepository
	runRepository         domaininterface.ISymbolScreeningRunRepository
	strategyScriptService *strategyscript.StrategyScriptService
}

func NewSymbolScreeningProfileService(
	profileRepository domaininterface.ISymbolScreeningProfileRepository,
	runRepository domaininterface.ISymbolScreeningRunRepository,
	strategyScriptService *strategyscript.StrategyScriptService,
) *SymbolScreeningProfileService {
	return &SymbolScreeningProfileService{
		profileRepository:     profileRepository,
		runRepository:         runRepository,
		strategyScriptService: strategyScriptService,
	}
}

func (profileService *SymbolScreeningProfileService) List(
	executionContext context.Context, ownerID uint,
) ([]symbolscreening.SymbolScreeningProfileDto, error) {
	profiles, findError := profileService.profileRepository.FindAllByOwner(executionContext, ownerID)
	if findError != nil {
		return nil, findError
	}

	profileDtos := make([]symbolscreening.SymbolScreeningProfileDto, 0, len(profiles))
	for _, profile := range profiles {
		profileDtos = append(profileDtos, profile.ToDto())
	}

	return profileDtos, nil
}

func (profileService *SymbolScreeningProfileService) Get(
	executionContext context.Context, ownerID uint, id uint,
) (symbolscreening.SymbolScreeningProfileDto, error) {
	profile, found, findError := profileService.profileRepository.FindOneOwned(executionContext, ownerID, id)
	if findError != nil {
		return symbolscreening.SymbolScreeningProfileDto{}, findError
	}
	if !found {
		return symbolscreening.SymbolScreeningProfileDto{}, symbolscreening.ErrSymbolScreeningProfileNotFound
	}

	return profile.ToDto(), nil
}

func (profileService *SymbolScreeningProfileService) Create(
	executionContext context.Context, ownerID uint, writeDto symbolscreening.SymbolScreeningProfileWriteDto,
) (symbolscreening.SymbolScreeningProfileDto, error) {
	profileDomain, _, prepareError := profileService.acceptedProfile(executionContext, ownerID, writeDto, 0)
	if prepareError != nil {
		return symbolscreening.SymbolScreeningProfileDto{}, prepareError
	}

	saved, saveError := profileService.profileRepository.Save(executionContext, profileDomain.ToEntity())
	if saveError != nil {
		return symbolscreening.SymbolScreeningProfileDto{}, saveError
	}

	return saved.ToDto(), nil
}

func (profileService *SymbolScreeningProfileService) Update(
	executionContext context.Context, ownerID uint, id uint, writeDto symbolscreening.SymbolScreeningProfileWriteDto,
) (symbolscreening.SymbolScreeningProfileDto, error) {
	stored, found, findError := profileService.profileRepository.FindOneOwned(executionContext, ownerID, id)
	if findError != nil {
		return symbolscreening.SymbolScreeningProfileDto{}, findError
	}
	if !found {
		return symbolscreening.SymbolScreeningProfileDto{}, symbolscreening.ErrSymbolScreeningProfileNotFound
	}

	profileDomain, _, prepareError := profileService.acceptedProfile(executionContext, ownerID, writeDto, id)
	if prepareError != nil {
		return symbolscreening.SymbolScreeningProfileDto{}, prepareError
	}

	saved, saveError := profileService.profileRepository.Save(executionContext, profileDomain.Replacing(stored).ToEntity())
	if saveError != nil {
		return symbolscreening.SymbolScreeningProfileDto{}, saveError
	}

	return saved.ToDto(), nil
}

func (profileService *SymbolScreeningProfileService) Delete(
	executionContext context.Context, ownerID uint, id uint,
) error {
	_, found, findError := profileService.profileRepository.FindOneOwned(executionContext, ownerID, id)
	if findError != nil {
		return findError
	}
	if !found {
		return symbolscreening.ErrSymbolScreeningProfileNotFound
	}

	activeCount, countError := profileService.runRepository.CountActiveByProfile(executionContext, id)
	if countError != nil {
		return countError
	}
	if activeCount > 0 {
		return symbolscreening.ErrSymbolScreeningProfileInUse
	}

	return profileService.profileRepository.DeleteOwned(executionContext, ownerID, id)
}

// SnapshotFor freezes the profile and its script as they are now, re-checking the script since it may have changed since the profile was saved.
func (profileService *SymbolScreeningProfileService) SnapshotFor(
	executionContext context.Context, ownerID uint, id uint,
) (symbolscreening.SymbolScreeningSnapshotDto, error) {
	stored, found, findError := profileService.profileRepository.FindOneOwned(executionContext, ownerID, id)
	if findError != nil {
		return symbolscreening.SymbolScreeningSnapshotDto{}, findError
	}
	if !found {
		return symbolscreening.SymbolScreeningSnapshotDto{}, symbolscreening.ErrSymbolScreeningProfileNotFound
	}

	profileDomain, runnableScript, prepareError := profileService.acceptedProfile(
		executionContext, ownerID, stored.ToWriteDto(), id)
	if prepareError != nil {
		return symbolscreening.SymbolScreeningSnapshotDto{}, prepareError
	}

	return profileDomain.ToSnapshot(runnableScript), nil
}

// acceptedProfile validates the figures, the script and the name together, since saving and snapshotting must refuse the same things.
func (profileService *SymbolScreeningProfileService) acceptedProfile(
	executionContext context.Context, ownerID uint, writeDto symbolscreening.SymbolScreeningProfileWriteDto, exceptID uint,
) (symbolscreening.SymbolScreeningProfileDomain, strategyscript.RunnableStrategyScriptDto, error) {
	profileDomain, validationError := symbolscreening.NewSymbolScreeningProfileDomain(ownerID, writeDto)
	if validationError != nil {
		return symbolscreening.SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{}, validationError
	}

	runnableScript, resolveError := profileService.strategyScriptService.ResolveOwnedStrategyScript(
		executionContext, ownerID, writeDto.StrategyScriptID)
	if resolveError != nil {
		return symbolscreening.SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{}, resolveError
	}
	if acceptError := profileDomain.AcceptScript(runnableScript); acceptError != nil {
		return symbolscreening.SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{}, acceptError
	}

	nameTaken, nameError := profileService.profileRepository.ExistsName(
		executionContext, ownerID, profileDomain.ToEntity().Name, exceptID)
	if nameError != nil {
		return symbolscreening.SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{}, nameError
	}
	if nameTaken {
		return symbolscreening.SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{},
			symbolscreening.ErrSymbolScreeningProfileNameTaken
	}

	return profileDomain, runnableScript, nil
}

// ReadNamesUsingStrategyScript names the screening profiles screening with the script.
func (profileService *SymbolScreeningProfileService) ReadNamesUsingStrategyScript(
	executionContext context.Context, strategyScriptID uint,
) ([]string, error) {
	return profileService.profileRepository.FindNamesByStrategyScript(executionContext, strategyScriptID)
}
