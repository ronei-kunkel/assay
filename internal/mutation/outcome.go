package mutation

import (
	"errors"
	"fmt"
	"strings"
)

// Outcome is what happened to one mutant.
type Outcome string

const (
	// Killed means the selected tests noticed the injected fault.
	Killed Outcome = "killed"
	// Survived means the tests passed with the fault in place.
	Survived Outcome = "survived"
	// Timeout means the mutant made the suite hang. Indeterminate, so it counts
	// against the score rather than being quietly dropped.
	Timeout Outcome = "timeout"
	// Invalid means the mutant did not compile. It measured nothing about the
	// tests, so it is excluded from the score and reported separately.
	Invalid Outcome = "invalid"
)

// Classify turns a `go test` outcome into a mutation outcome.
func Classify(err error, output string) Outcome {
	return ClassifyRun(err != nil, false, output)
}

// ClassifyRun classifies a completed run.
func ClassifyRun(failed, timedOut bool, output string) Outcome {
	switch {
	case timedOut:
		return Timeout
	case !failed:
		return Survived
	case IsBuildFailure(output):
		return Invalid
	default:
		return Killed
	}
}

// IsBuildFailure reports whether the failure was a compile error rather than a
// test failure. Go prints "[build failed]" in that case.
func IsBuildFailure(output string) bool {
	return strings.Contains(output, "[build failed]") || strings.Contains(output, "build failed")
}

// Detail extracts a short, human-useful reason from go test output.
func Detail(outcome Outcome, output string) string {
	if outcome == Survived {
		return ""
	}
	lines := strings.Split(output, "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		switch outcome {
		case Killed:
			if strings.Contains(trimmed, "--- FAIL") || strings.Contains(trimmed, "panic:") ||
				strings.HasPrefix(trimmed, "FAIL") || strings.Contains(trimmed, "Error:") {
				return truncate(trimmed)
			}
		case Invalid:
			if strings.Contains(trimmed, "build failed") || strings.Contains(trimmed, ".go:") {
				return truncate(trimmed)
			}
		case Timeout:
			return truncate(trimmed)
		}
	}
	if len(lines) > 0 {
		return truncate(strings.TrimSpace(lines[0]))
	}
	return ""
}

func truncate(s string) string {
	if len(s) > 200 {
		return s[:197] + "…"
	}
	return s
}

// ErrBaseline is returned when the unmutated suite is already failing: a
// mutation score computed on a red baseline is meaningless.
var ErrBaseline = errors.New("baseline test run is failing")

// BaselineError carries the observed failure.
type BaselineError struct {
	Output string
}

func (e *BaselineError) Error() string {
	line := strings.TrimSpace(strings.SplitN(e.Output, "\n", 2)[0])
	return fmt.Sprintf("%v: %s", ErrBaseline, truncate(line))
}

func (e *BaselineError) Unwrap() error { return ErrBaseline }
