package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

// semanticProjection is the exact content a human affirms. Only these fields
// are covered by the approval digest.
//
// Obligations, surfaces and verification are deliberately excluded: they are
// mechanical. The AI fills them, the machine reverifies them, and changing them
// must not require a new human signature.
type semanticProjection struct {
	ID         string         `json:"id"`
	Title      string         `json:"title"`
	Risk       Risk           `json:"risk"`
	Intent     Intent         `json:"intent"`
	Invariants []Invariant    `json:"invariants"`
	Decisions  []Decision     `json:"decisions"`
	Waivers    []waiverDigest `json:"waivers"`
}

type waiverDigest struct {
	ID       string `json:"id"`
	Location string `json:"location"`
	Reason   string `json:"reason"`
}

// SemanticDigest returns the hash a human approval must be bound to.
//
// The projection is normalised (invariants and decisions sorted by id) so that
// reordering the file never invalidates an approval, while changing a single
// word of intent or of an invariant always does.
func SemanticDigest(c *Contract) string {
	p := semanticProjection{
		ID:         c.ID,
		Title:      c.Title,
		Risk:       c.Risk,
		Intent:     c.Intent,
		Invariants: append([]Invariant(nil), c.Invariants...),
		Decisions:  append([]Decision(nil), c.Decisions...),
		Waivers:    make([]waiverDigest, 0, len(c.Waivers)),
	}

	for _, w := range c.Waivers {
		p.Waivers = append(p.Waivers, waiverDigest{ID: w.ID, Location: w.Location, Reason: w.Reason})
	}
	sort.Slice(p.Waivers, func(i, j int) bool {
		if p.Waivers[i].Location != p.Waivers[j].Location {
			return p.Waivers[i].Location < p.Waivers[j].Location
		}
		return p.Waivers[i].ID < p.Waivers[j].ID
	})

	sort.Slice(p.Invariants, func(i, j int) bool { return p.Invariants[i].ID < p.Invariants[j].ID })
	sort.Slice(p.Decisions, func(i, j int) bool { return p.Decisions[i].ID < p.Decisions[j].ID })

	// Decisions are normalised to their semantic core: who answered when is
	// provenance, not meaning.
	for i := range p.Decisions {
		chosen := p.Decisions[i].Chosen
		p.Decisions[i] = Decision{
			ID:       p.Decisions[i].ID,
			Question: p.Decisions[i].Question,
			Options:  p.Decisions[i].Options,
			Chosen:   chosen,
		}
	}

	// json.Marshal is deterministic for structs and slices of structs: field
	// order is declaration order, and there are no maps in the projection.
	data, err := json.Marshal(p)
	if err != nil {
		// Unreachable: the projection contains only marshalable values.
		panic("assay: semantic projection is not marshalable: " + err.Error())
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// ApprovalIsCurrent reports whether a human approval exists and is bound to the
// current semantic content of the contract.
func (c *Contract) ApprovalIsCurrent() bool {
	if c.Approval == nil || c.Approval.Human == nil {
		return false
	}
	return c.Approval.Human.Digest == SemanticDigest(c)
}
