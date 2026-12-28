package yaegi

import (
	"errors"

	"github.com/CodeMachine0121/go-trading/internal/strategyscript"
)

// strategyScriptParameterReader panics on an undeclared parameter rather than returning zero, which could yield
// plausible but wrong values or unbounded loops; the recorded name drives the report.
type strategyScriptParameterReader struct {
	parameters strategyscript.StrategyScriptParametersDomain
	missing    string
	hasMissing bool
}

func (s *strategyScriptParameterReader) lookbackCount(name string) int {
	lookbackCount, isDeclared := s.parameters.LookbackCountOf(name)
	if !isDeclared {
		s.recordMissing(name)
	}

	return lookbackCount
}

func (s *strategyScriptParameterReader) number(name string) float64 {
	number, isDeclared := s.parameters.NumberOf(name)
	if !isDeclared {
		s.recordMissing(name)
	}

	return number
}

func (s *strategyScriptParameterReader) boolean(name string) bool {
	isTrue, isDeclared := s.parameters.BooleanOf(name)
	if !isDeclared {
		s.recordMissing(name)
	}

	return isTrue
}

// recordMissing keeps only the first missing name, since later ones are usually the same mistake.
func (s *strategyScriptParameterReader) recordMissing(name string) {
	if !s.hasMissing {
		s.missing = name
		s.hasMissing = true
	}

	panic(errParameterNotDeclared)
}

func (s *strategyScriptParameterReader) missingName() (string, bool) {
	return s.missing, s.hasMissing
}

// errParameterNotDeclared distinguishes the reader's panic from one the script caused.
var errParameterNotDeclared = errors.New("indicator parameter not declared")
