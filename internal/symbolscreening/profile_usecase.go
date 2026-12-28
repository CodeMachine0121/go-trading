package symbolscreening

import (
	"context"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// SymbolScreeningProfileUseCase keeps the profiles a person screens with.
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
	ctx context.Context, ownerID uint,
) ([]SymbolScreeningProfileDto, error) {
	profiles, err := u.profileRepository.ListByOwner(ctx, ownerID)
	if err != nil {
		return nil, err
	}

	profileDtos := make([]SymbolScreeningProfileDto, 0, len(profiles))
	for _, profile := range profiles {
		profileDtos = append(profileDtos, profile.ToDto())
	}

	return profileDtos, nil
}

func (u *SymbolScreeningProfileUseCase) Get(
	ctx context.Context, ownerID uint, id uint,
) (SymbolScreeningProfileDto, error) {
	profile, err := u.findOwned(ctx, ownerID, id)
	if err != nil {
		return SymbolScreeningProfileDto{}, err
	}

	return profile.ToDto(), nil
}

func (u *SymbolScreeningProfileUseCase) Create(
	ctx context.Context, ownerID uint, writeDto SymbolScreeningProfileWriteDto,
) (SymbolScreeningProfileDto, error) {
	profileDomain, _, err := u.acceptedProfile(ctx, ownerID, writeDto, 0)
	if err != nil {
		return SymbolScreeningProfileDto{}, err
	}

	saved, err := u.profileRepository.Save(ctx, profileDomain.ToEntity())
	if err != nil {
		return SymbolScreeningProfileDto{}, err
	}

	return saved.ToDto(), nil
}

func (u *SymbolScreeningProfileUseCase) Update(
	ctx context.Context, ownerID uint, id uint, writeDto SymbolScreeningProfileWriteDto,
) (SymbolScreeningProfileDto, error) {
	stored, err := u.findOwned(ctx, ownerID, id)
	if err != nil {
		return SymbolScreeningProfileDto{}, err
	}

	profileDomain, _, err := u.acceptedProfile(ctx, ownerID, writeDto, id)
	if err != nil {
		return SymbolScreeningProfileDto{}, err
	}

	saved, err := u.profileRepository.Save(ctx, profileDomain.Replacing(stored).ToEntity())
	if err != nil {
		return SymbolScreeningProfileDto{}, err
	}

	return saved.ToDto(), nil
}

func (u *SymbolScreeningProfileUseCase) Delete(
	ctx context.Context, ownerID uint, id uint,
) error {
	if _, err := u.findOwned(ctx, ownerID, id); err != nil {
		return err
	}

	activeCount, err := u.runRepository.CountActiveByProfile(ctx, id)
	if err != nil {
		return err
	}
	if activeCount > 0 {
		return ErrSymbolScreeningProfileInUse
	}

	return u.profileRepository.DeleteOwned(ctx, ownerID, id)
}

// SnapshotFor freezes the profile and its script as they are now, re-checking the script since it may have changed
// since the profile was saved.
func (u *SymbolScreeningProfileUseCase) SnapshotFor(
	ctx context.Context, ownerID uint, id uint,
) (SymbolScreeningSnapshotDto, error) {
	stored, err := u.findOwned(ctx, ownerID, id)
	if err != nil {
		return SymbolScreeningSnapshotDto{}, err
	}

	profileDomain, runnableScript, err := u.acceptedProfile(
		ctx, ownerID, stored.ToWriteDto(), id)
	if err != nil {
		return SymbolScreeningSnapshotDto{}, err
	}

	return profileDomain.ToSnapshot(runnableScript), nil
}

// findOwned answers someone else's profile as missing, like one that never existed.
func (u *SymbolScreeningProfileUseCase) findOwned(
	ctx context.Context, ownerID uint, id uint,
) (SymbolScreeningProfile, error) {
	profile, found, err := u.profileRepository.FindByOwnerAndID(ctx, ownerID, id)
	if err != nil {
		return SymbolScreeningProfile{}, err
	}
	if !found {
		return SymbolScreeningProfile{}, ErrSymbolScreeningProfileNotFound
	}

	return profile, nil
}

// acceptedProfile validates the figures, the script and the name together, since saving and snapshotting must refuse
// the same things.
func (u *SymbolScreeningProfileUseCase) acceptedProfile(
	ctx context.Context, ownerID uint, writeDto SymbolScreeningProfileWriteDto, exceptID uint,
) (SymbolScreeningProfileDomain, strategyscript.RunnableStrategyScriptDto, error) {
	profileDomain, err := NewSymbolScreeningProfileDomain(ownerID, writeDto)
	if err != nil {
		return SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{}, err
	}

	runnableScript, err := u.strategyScriptAccessUseCase.ResolveOwned(
		ctx, ownerID, writeDto.StrategyScriptID)
	if err != nil {
		return SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{}, err
	}
	if acceptError := profileDomain.AcceptScript(runnableScript); acceptError != nil {
		return SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{}, acceptError
	}

	nameTaken, err := u.profileRepository.ExistsName(
		ctx, ownerID, profileDomain.ToEntity().Name, exceptID)
	if err != nil {
		return SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{}, err
	}
	if nameTaken {
		return SymbolScreeningProfileDomain{}, strategyscript.RunnableStrategyScriptDto{},
			ErrSymbolScreeningProfileNameTaken
	}

	return profileDomain, runnableScript, nil
}

// ListNamesUsingStrategyScript names the screening profiles screening with the script.
func (u *SymbolScreeningProfileUseCase) ListNamesUsingStrategyScript(
	ctx context.Context, strategyScriptID uint,
) ([]string, error) {
	return u.profileRepository.ListNamesByStrategyScript(ctx, strategyScriptID)
}
