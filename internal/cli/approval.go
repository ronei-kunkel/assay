package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ronei-kunkel/assay/internal/contract"
	"github.com/ronei-kunkel/assay/internal/yamlstore"
)

// now is a variable so tests could pin time if needed.
var now = func() time.Time { return time.Now().UTC() }

const timeLayout = time.RFC3339

// resolveContract returns the single contract a mutating command should act on.
func (a *app) resolveContract(args []string) (string, error) {
	if len(args) > 1 {
		return "", errors.New("expected at most one contract path")
	}
	if len(args) == 1 {
		cwd, _ := os.Getwd()
		p := args[0]
		if !filepath.IsAbs(p) {
			p = filepath.Join(cwd, p)
		}
		return filepath.Clean(p), nil
	}

	paths, err := a.contractPaths(nil, true)
	if err != nil {
		return "", err
	}
	if len(paths) != 1 {
		var names []string
		for _, p := range paths {
			names = append(names, relTo(a.root, p))
		}
		return "", fmt.Errorf("specify a contract path; the registry has %d: %s", len(paths), strings.Join(names, ", "))
	}
	return paths[0], nil
}

func (a *app) loadContract(path string) (*contract.Contract, error) {
	return contract.Load(path)
}

func (a *app) cmdContractDecisions(args []string) int {
	fs := flag.NewFlagSet("contract decisions", flag.ContinueOnError)
	fs.SetOutput(a.err)
	asJSON := fs.Bool("json", false, "emit machine-readable output")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}
	path, err := a.resolveContract(fs.Args())
	if err != nil {
		fmt.Fprintf(a.err, "assay contract decisions: %v\n", err)
		return ExitUsage
	}

	if sub := a.appForPath(path); sub != nil {
		return sub.cmdContractDecisions(args)
	}
	c, err := a.loadContract(path)
	if err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}

	type decisionView struct {
		contract.Decision
		Open bool `json:"open"`
	}
	views := make([]decisionView, 0, len(c.Decisions))
	open := 0
	for _, d := range c.Decisions {
		isOpen := d.Chosen == ""
		if isOpen {
			open++
		}
		views = append(views, decisionView{Decision: d, Open: isOpen})
	}

	if *asJSON {
		data, _ := json.MarshalIndent(struct {
			ID        string         `json:"id"`
			State     contract.State `json:"state"`
			Open      int            `json:"open"`
			Decisions []decisionView `json:"decisions"`
		}{c.ID, c.State, open, views}, "", "  ")
		fmt.Fprintln(a.out, string(data))
		return ExitOK
	}

	fmt.Fprintf(a.out, "%s · %s · %d open decision(s)\n\n", c.ID, c.State, open)
	if len(c.Decisions) == 0 {
		fmt.Fprintln(a.out, "  none. Nothing here needs a human judgement.")
		return ExitOK
	}
	for _, d := range c.Decisions {
		mark := "open    "
		if d.Chosen != "" {
			mark = "answered"
		}
		fmt.Fprintf(a.out, "  [%s] %s", mark, d.ID)
		if d.RaisedBy != "" {
			fmt.Fprintf(a.out, " (raised by %s", d.RaisedBy)
			if d.RaisedAt != "" {
				fmt.Fprintf(a.out, ", %s", ago(d.RaisedAt))
			}
			fmt.Fprint(a.out, ")")
		}
		fmt.Fprintln(a.out)
		fmt.Fprintf(a.out, "      %s\n", d.Question)
		if len(d.Options) > 0 {
			fmt.Fprintf(a.out, "      options: %s\n", strings.Join(d.Options, " | "))
		}
		if d.Consequence != "" {
			fmt.Fprintf(a.out, "      consequence: %s\n", d.Consequence)
		}
		if d.Chosen == "" {
			fmt.Fprintf(a.out, "      → assay contract decide --id %s --choose \"<option>\"\n", d.ID)
		} else {
			fmt.Fprintf(a.out, "      → chosen: %q", d.Chosen)
			if d.AnsweredBy != "" {
				fmt.Fprintf(a.out, " by %s", d.AnsweredBy)
			}
			fmt.Fprintln(a.out)
		}
		fmt.Fprintln(a.out)
	}
	if open > 0 {
		fmt.Fprintf(a.out, "A contract cannot be approved while %d decision(s) are open.\n", open)
	}
	return ExitOK
}

func (a *app) cmdContractRaise(args []string) int {
	fs := flag.NewFlagSet("contract raise", flag.ContinueOnError)
	fs.SetOutput(a.err)
	id := fs.String("id", "", "decision id, e.g. D1")
	question := fs.String("question", "", "the product question only a human can answer")
	consequence := fs.String("consequence", "", "what changes depending on the answer")
	by := fs.String("by", "ai", "who is raising the decision")
	var options stringList
	fs.Var(&options, "option", "an allowed answer (repeatable)")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}
	path, err := a.resolveContract(fs.Args())
	if err != nil {
		fmt.Fprintf(a.err, "assay contract raise: %v\n", err)
		return ExitUsage
	}

	if sub := a.appForPath(path); sub != nil {
		return sub.cmdContractRaise(args)
	}
	if strings.TrimSpace(*id) == "" || strings.TrimSpace(*question) == "" {
		fmt.Fprint(a.err, "assay contract raise: --id and --question are required\n")
		return ExitUsage
	}
	if len(options) == 1 {
		fmt.Fprint(a.err, "assay contract raise: give at least two options, or none\n")
		return ExitUsage
	}

	c, err := a.loadContract(path)
	if err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	if c.State == contract.StateMerged || c.State == contract.StateAbandoned {
		fmt.Fprintf(a.err, "assay: contract is %s; it cannot take new decisions\n", c.State)
		return ExitFindings
	}
	if c.State.AtLeast(contract.StateApproved) {
		fmt.Fprintf(a.err, "assay: contract is %s; reopen it first:\n  assay contract state --to in_review\n", c.State)
		return ExitFindings
	}
	for _, d := range c.Decisions {
		if d.ID == *id {
			fmt.Fprintf(a.err, "assay: decision %q already exists\n", *id)
			return ExitFindings
		}
	}

	d := contract.Decision{
		ID:          *id,
		Question:    *question,
		Options:     options,
		RaisedBy:    *by,
		RaisedAt:    now().Format(timeLayout),
		Consequence: *consequence,
	}
	c.Decisions = append(c.Decisions, d)

	doc, err := yamlstore.Load(path)
	if err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	if err := doc.AppendToSequence("decisions", d); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	if err := doc.Save(); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}

	fmt.Fprintf(a.out, "raised %s in %s\n", d.ID, relTo(a.root, path))
	if len(options) > 0 {
		fmt.Fprintf(a.out, "  options: %s\n", strings.Join(options, " | "))
	}
	fmt.Fprintf(a.out, "\nThis changed the semantic content. The next approval must cover it:\n  assay contract decisions %s\n", relTo(a.root, path))
	return ExitOK
}

func (a *app) cmdContractDecide(args []string) int {
	fs := flag.NewFlagSet("contract decide", flag.ContinueOnError)
	fs.SetOutput(a.err)
	id := fs.String("id", "", "decision id")
	choose := fs.String("choose", "", "the chosen answer")
	by := fs.String("by", "", "who answered (required)")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}
	path, err := a.resolveContract(fs.Args())
	if err != nil {
		fmt.Fprintf(a.err, "assay contract decide: %v\n", err)
		return ExitUsage
	}

	if sub := a.appForPath(path); sub != nil {
		return sub.cmdContractDecide(args)
	}
	if strings.TrimSpace(*id) == "" || strings.TrimSpace(*choose) == "" || strings.TrimSpace(*by) == "" {
		fmt.Fprint(a.err, "assay contract decide: --id, --choose and --by are required\n")
		return ExitUsage
	}

	c, err := a.loadContract(path)
	if err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	if c.State.AtLeast(contract.StateApproved) {
		fmt.Fprintf(a.err, "assay: contract is %s; answering now would silently change approved content.\nReopen first:\n  assay contract state --to in_review\n", c.State)
		return ExitFindings
	}

	var target *contract.Decision
	for i := range c.Decisions {
		if c.Decisions[i].ID == *id {
			target = &c.Decisions[i]
			break
		}
	}
	if target == nil {
		fmt.Fprintf(a.err, "assay: no decision %q in %s\n", *id, relTo(a.root, path))
		return ExitFindings
	}
	if len(target.Options) > 0 {
		ok := false
		for _, o := range target.Options {
			if strings.EqualFold(strings.TrimSpace(o), strings.TrimSpace(*choose)) {
				ok = true
				*choose = o
				break
			}
		}
		if !ok {
			fmt.Fprintf(a.err, "assay: %q is not one of the declared options %v\n", *choose, target.Options)
			return ExitFindings
		}
	}

	answeredAt := now().Format(timeLayout)
	target.Chosen = *choose
	target.AnsweredBy = *by
	target.AnsweredAt = answeredAt

	doc, err := yamlstore.Load(path)
	if err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	if err := doc.SetInSequence("decisions", "id", *id,
		yamlstore.Change{Key: "chosen", Value: target.Chosen},
		yamlstore.Change{Key: "answered_by", Value: target.AnsweredBy},
		yamlstore.Change{Key: "answered_at", Value: target.AnsweredAt},
	); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	if err := doc.Save(); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}

	open := contract.OpenDecisions(c)
	fmt.Fprintf(a.out, "decided %s = %q (by %s)\n", *id, target.Chosen, *by)
	if len(open) > 0 {
		fmt.Fprintf(a.out, "%d decision(s) still open: ", len(open))
		var ids []string
		for _, d := range open {
			ids = append(ids, d.ID)
		}
		fmt.Fprintln(a.out, strings.Join(ids, ", "))
	} else {
		fmt.Fprintln(a.out, "all decisions answered")
	}
	return ExitOK
}

func (a *app) cmdContractAttest(args []string) int {
	fs := flag.NewFlagSet("contract ai-attest", flag.ContinueOnError)
	fs.SetOutput(a.err)
	actor := fs.String("actor", "", "who derived the contract, e.g. harness/model@revision")
	attestation := fs.String("attestation", "", "what the machine actually did")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}
	path, err := a.resolveContract(fs.Args())
	if err != nil {
		fmt.Fprintf(a.err, "assay contract ai-attest: %v\n", err)
		return ExitUsage
	}

	if sub := a.appForPath(path); sub != nil {
		return sub.cmdContractAttest(args)
	}
	if strings.TrimSpace(*actor) == "" {
		fmt.Fprint(a.err, "assay contract ai-attest: --actor is required\n")
		return ExitUsage
	}

	c, err := a.loadContract(path)
	if err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	if rep := a.validateStruct(c, path); !rep.OK(false) {
		a.printReport(rep)
		fmt.Fprintln(a.err, "\nassay: refusing to attest a contract that does not validate")
		return ExitFindings
	}
	if c.State.AtLeast(contract.StateApproved) {
		fmt.Fprintf(a.err, "assay: contract is already %s; reopen it before re-attesting:\n  assay contract state --to in_review\n", c.State)
		return ExitFindings
	}

	if c.Approval == nil {
		c.Approval = &contract.Approval{}
	}
	c.Approval.AI = &contract.AIAttestation{
		Actor:       *actor,
		At:          now().Format(timeLayout),
		Attestation: *attestation,
		Digest:      contract.SemanticDigest(c),
	}
	if c.State == contract.StateDraft {
		if err := contract.Advance(c, contract.StateInReview); err != nil {
			fmt.Fprintf(a.err, "assay: %v\n", err)
			return ExitFindings
		}
	}

	if err := saveApprovalAndState(path, c); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	fmt.Fprintf(a.out, "attested %s by %s · state %s\n", c.ID, *actor, c.State)
	fmt.Fprintf(a.out, "semantic digest %s\n", shortDigest(contract.SemanticDigest(c)))
	return ExitOK
}

func (a *app) cmdContractApprove(args []string) int {
	fs := flag.NewFlagSet("contract approve", flag.ContinueOnError)
	fs.SetOutput(a.err)
	actor := fs.String("actor", "", "who is approving (required)")
	allMust := fs.Bool("all-must", false, "affirm every must invariant")
	var affirm stringList
	fs.Var(&affirm, "affirm", "invariant id this person personally judged (repeatable)")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}
	path, err := a.resolveContract(fs.Args())
	if err != nil {
		fmt.Fprintf(a.err, "assay contract approve: %v\n", err)
		return ExitUsage
	}

	if sub := a.appForPath(path); sub != nil {
		return sub.cmdContractApprove(args)
	}
	if strings.TrimSpace(*actor) == "" {
		fmt.Fprint(a.err, "assay contract approve: --actor is required\n")
		return ExitUsage
	}

	c, err := a.loadContract(path)
	if err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	if c.State == contract.StateDraft {
		fmt.Fprint(a.err, "assay: the contract is still a draft; attest it first:\n  assay contract ai-attest --actor <ai>\n")
		return ExitFindings
	}
	if c.State.AtLeast(contract.StateApproved) {
		fmt.Fprintf(a.err, "assay: contract is already %s;\nrevise it explicitly:\n  assay contract state --to in_review\n", c.State)
		return ExitFindings
	}
	if c.State != contract.StateInReview {
		fmt.Fprintf(a.err, "assay: cannot approve from state %q\n", c.State)
		return ExitFindings
	}

	if open := contract.OpenDecisions(c); len(open) > 0 {
		var ids []string
		for _, d := range open {
			ids = append(ids, d.ID)
		}
		fmt.Fprintf(a.err, "assay: %d decision(s) are still open: %s\n", len(open), strings.Join(ids, ", "))
		fmt.Fprintf(a.err, "Answer them first:\n  assay contract decide <path> --id %s --choose \"<option>\" --by %s\n", open[0].ID, *actor)
		return ExitFindings
	}

	affirmed := append([]string(nil), affirm...)
	if *allMust {
		for _, inv := range c.Invariants {
			if inv.Criticality == contract.CriticalityMust && !contains(affirmed, inv.ID) {
				affirmed = append(affirmed, inv.ID)
			}
		}
	}
	if len(affirmed) == 0 {
		fmt.Fprint(a.err, "assay contract approve: name at least one invariant with --affirm, or pass --all-must\n")
		return ExitFindings
	}
	for _, id := range affirmed {
		if _, ok := c.InvariantByID(id); !ok {
			fmt.Fprintf(a.err, "assay: --affirm %q is not an invariant in this contract\n", id)
			return ExitFindings
		}
	}

	c.Approval.Human = &contract.HumanApproval{
		Actor:    *actor,
		At:       now().Format(timeLayout),
		Affirmed: affirmed,
	}
	c.Approval.Human.Digest = contract.SemanticDigest(c)

	if err := contract.Advance(c, contract.StateApproved); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}

	rep := a.validateStruct(c, path)
	if !rep.OK(false) {
		a.printReport(rep)
		fmt.Fprintln(a.err, "\nassay: approval produced an invalid contract; nothing was written")
		return ExitFindings
	}

	if err := saveApprovalAndState(path, c); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}

	fmt.Fprintf(a.out, "approved %s by %s\n", c.ID, *actor)
	fmt.Fprintf(a.out, "  digest   %s\n", shortDigest(c.Approval.Human.Digest))
	fmt.Fprintf(a.out, "  affirmed %s\n", strings.Join(affirmed, ", "))
	fmt.Fprintf(a.out, "  decisions %d answered\n", len(c.Decisions))
	if warns := rep.Warnings(); len(warns) > 0 {
		fmt.Fprintf(a.out, "  warnings %d\n", len(warns))
		for _, w := range warns {
			fmt.Fprintf(a.out, "    %s %s\n", w.Code, w.Text())
		}
	}
	fmt.Fprintf(a.out, "\nThe signature covers meaning, not bytes: editing intent, an invariant, risk or a decision will invalidate it.\n")
	return ExitOK
}

func (a *app) cmdContractState(args []string) int {
	fs := flag.NewFlagSet("contract state", flag.ContinueOnError)
	fs.SetOutput(a.err)
	to := fs.String("to", "", "target state")
	reason := fs.String("reason", "", "why (required to abandon)")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}
	path, err := a.resolveContract(fs.Args())
	if err != nil {
		fmt.Fprintf(a.err, "assay contract state: %v\n", err)
		return ExitUsage
	}

	if sub := a.appForPath(path); sub != nil {
		return sub.cmdContractState(args)
	}
	target := contract.State(strings.TrimSpace(*to))
	if !target.Valid() {
		fmt.Fprintf(a.err, "assay contract state: --to must be one of %v\n", []contract.State{
			contract.StateDraft, contract.StateInReview, contract.StateApproved,
			contract.StateImplementing, contract.StateVerified, contract.StateReconciled,
			contract.StateMerged, contract.StateAbandoned,
		})
		return ExitUsage
	}

	c, err := a.loadContract(path)
	if err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	if target == contract.StateAbandoned && strings.TrimSpace(*reason) == "" {
		fmt.Fprint(a.err, "assay contract state: abandoning requires --reason\n")
		return ExitUsage
	}

	from := c.State
	if err := contract.Advance(c, target); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}

	if err := saveApprovalAndState(path, c); err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}

	fmt.Fprintf(a.out, "%s: %s → %s\n", c.ID, from, c.State)
	if target == contract.StateInReview && from.AtLeast(contract.StateApproved) {
		fmt.Fprintln(a.out, "the human signature was revoked; re-approve after the semantic edit")
	}
	if target == contract.StateAbandoned {
		fmt.Fprintf(a.out, "reason: %s\n", *reason)
	}
	if next := contract.AllowedTransitions(c.State); len(next) > 0 {
		var names []string
		for _, s := range next {
			names = append(names, string(s))
		}
		fmt.Fprintf(a.out, "allowed from here: %s\n", strings.Join(names, ", "))
	}
	return ExitOK
}

func saveApprovalAndState(path string, c *contract.Contract) error {
	doc, err := yamlstore.Load(path)
	if err != nil {
		return err
	}
	if err := doc.Set("state", string(c.State)); err != nil {
		return err
	}
	if c.Approval == nil {
		if err := doc.Delete("approval"); err != nil {
			return err
		}
	} else if err := doc.Set("approval", c.Approval); err != nil {
		return err
	}
	return doc.Save()
}

func shortDigest(d string) string {
	if len(d) <= 23 {
		return d
	}
	return d[:23] + "…"
}

func ago(ts string) string {
	t, err := time.Parse(timeLayout, ts)
	if err != nil {
		return ts
	}
	d := now().Sub(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
