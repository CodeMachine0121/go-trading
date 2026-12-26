package symbolscreening

// SymbolScreeningCandidateDomain moves one candidate through its verdicts, so a stage is only ever set together with its reason.
type SymbolScreeningCandidateDomain struct {
	candidate SymbolScreeningCandidate
}

func NewSymbolScreeningCandidateDomain(candidate SymbolScreeningCandidate) SymbolScreeningCandidateDomain {
	return SymbolScreeningCandidateDomain{candidate: candidate}
}

func (candidateDomain SymbolScreeningCandidateDomain) Processing() SymbolScreeningCandidateDomain {
	candidateDomain.candidate.Status = string(SymbolScreeningCandidateProcessing)

	return candidateDomain
}

func (candidateDomain SymbolScreeningCandidateDomain) Passed(findings SymbolScreeningFindingsDto) SymbolScreeningCandidateDomain {
	return candidateDomain.endedAs(SymbolScreeningCandidatePassed, SymbolScreeningStageNone, "", findings)
}

func (candidateDomain SymbolScreeningCandidateDomain) Rejected(
	stage SymbolScreeningStageVo, reason string, findings SymbolScreeningFindingsDto,
) SymbolScreeningCandidateDomain {
	return candidateDomain.endedAs(SymbolScreeningCandidateRejected, stage, reason, findings)
}

// Unfinished keeps whatever figures were gathered before the failure.
func (candidateDomain SymbolScreeningCandidateDomain) Unfinished(
	reason string, findings SymbolScreeningFindingsDto,
) SymbolScreeningCandidateDomain {
	return candidateDomain.endedAs(SymbolScreeningCandidateUnfinished, SymbolScreeningStageNone, reason, findings)
}

func (candidateDomain SymbolScreeningCandidateDomain) endedAs(
	status SymbolScreeningCandidateStatusVo, stage SymbolScreeningStageVo, reason string,
	findings SymbolScreeningFindingsDto,
) SymbolScreeningCandidateDomain {
	candidateDomain.candidate.Status = string(status)
	candidateDomain.candidate.Stage = string(stage)
	candidateDomain.candidate.Reason = reason
	candidateDomain.candidate.Findings = findings

	return candidateDomain
}

func (candidateDomain SymbolScreeningCandidateDomain) ToEntity() SymbolScreeningCandidate {
	return candidateDomain.candidate
}
