package contract

import (
	"fmt"
)

// TransitionError explains why a state change was refused.
type TransitionError struct {
	From   State
	To     State
	Reason string
}

func (e *TransitionError) Error() string {
	if e.Reason != "" {
		return fmt.Sprintf("cannot move from %q to %q: %s", e.From, e.To, e.Reason)
	}
	return fmt.Sprintf("cannot move from %q to %q", e.From, e.To)
}

// transitions is the allowed forward/rollback graph. Reopening to in_review is
// always available before merge, because semantic content can be revised at any
// time — and revising it must cost the signature.
var transitions = map[State][]State{
	StateDraft:        {StateInReview, StateAbandoned},
	StateInReview:     {StateApproved, StateDraft, StateAbandoned},
	StateApproved:     {StateImplementing, StateInReview, StateAbandoned},
	StateImplementing: {StateVerified, StateApproved, StateInReview, StateAbandoned},
	StateVerified:     {StateReconciled, StateImplementing, StateInReview, StateAbandoned},
	StateReconciled:   {StateMerged, StateVerified, StateAbandoned},
	StateMerged:       {},
	StateAbandoned:    {},
}

// CanTransition reports whether the state machine allows from → to.
func CanTransition(from, to State) bool {
	for _, allowed := range transitions[from] {
		if allowed == to {
			return true
		}
	}
	return false
}

// AllowedTransitions returns the states reachable from the current one.
func AllowedTransitions(from State) []State {
	return append([]State(nil), transitions[from]...)
}

// OpenDecisions returns decisions with no chosen answer.
func OpenDecisions(c *Contract) []Decision {
	var out []Decision
	for _, d := range c.Decisions {
		if d.Chosen == "" {
			out = append(out, d)
		}
	}
	return out
}

// Advance applies a state transition in place, enforcing every guard.
//
// The guards are deliberately narrow: a state can only be claimed when the
// artifact that justifies it already exists. There is no --force.
func Advance(c *Contract, to State) error {
	if !to.Valid() {
		return &TransitionError{From: c.State, To: to, Reason: "unknown state"}
	}
	if to == c.State {
		return &TransitionError{From: c.State, To: to, Reason: "already in this state"}
	}
	if !CanTransition(c.State, to) {
		return &TransitionError{
			From:   c.State,
			To:     to,
			Reason: fmt.Sprintf("allowed from here: %v", transitions[c.State]),
		}
	}

	switch to {
	case StateApproved:
		if c.Approval == nil || c.Approval.AI == nil {
			return &TransitionError{From: c.State, To: to, Reason: "no machine attestation; run `assay contract ai-attest`"}
		}
		if c.Approval.Human == nil {
			return &TransitionError{From: c.State, To: to, Reason: "no human approval; run `assay contract approve`"}
		}
		if !c.ApprovalIsCurrent() {
			return &TransitionError{From: c.State, To: to, Reason: "the human approval does not match the current semantic content"}
		}
		if open := OpenDecisions(c); len(open) > 0 {
			return &TransitionError{From: c.State, To: to,
				Reason: fmt.Sprintf("%d decision(s) still open, starting with %q", len(open), open[0].ID)}
		}

	case StateImplementing, StateVerified, StateReconciled, StateMerged:
		if !c.ApprovalIsCurrent() {
			return &TransitionError{From: c.State, To: to, Reason: "the human approval does not match the current semantic content"}
		}
	}

	switch to {
	case StateVerified, StateReconciled:
		if c.Verification.Evidence == nil || c.Verification.Evidence.Digest == "" {
			return &TransitionError{From: c.State, To: to,
				Reason: "no evidence bundle recorded; a verified state cannot be claimed without evidence"}
		}
		if c.Verification.Verdict != VerdictPass {
			return &TransitionError{From: c.State, To: to,
				Reason: "the recorded evidence did not pass the tier policy"}
		}
	}

	switch to {
	case StateDraft:
		c.Approval = nil
	case StateInReview:
		// Reopening revokes the signature but keeps the machine attestation,
		// which is still a true statement about what was derived.
		if c.Approval != nil {
			c.Approval.Human = nil
		}
	}

	c.State = to
	return nil
}
