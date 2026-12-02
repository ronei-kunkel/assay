package cli

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ronei-kunkel/assay/internal/contract"
)

type nextAction struct {
	Action  string `json:"action"`
	Command string `json:"command,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

type nextResult struct {
	Contract string       `json:"contract,omitempty"`
	State    string       `json:"state"`
	Summary  string       `json:"summary"`
	Allowed  []nextAction `json:"allowed,omitempty"`
	Required []nextAction `json:"required,omitempty"`
	Blocked  []nextAction `json:"blocked,omitempty"`
}

func (a *app) cmdNext(args []string) int {
	fs := flag.NewFlagSet("next", flag.ContinueOnError)
	fs.SetOutput(a.err)
	asJSON := fs.Bool("json", false, "emit machine-readable output")
	if err := parseArgs(fs, args); err != nil {
		return ExitUsage
	}

	path, none, err := a.optionalContract(fs.Args())
	if err != nil {
		fmt.Fprintf(a.err, "assay next: %v\n", err)
		return ExitUsage
	}
	if none {
		if ws, wsErr := a.loadWorkspace(); wsErr == nil && ws != nil {
			var ids []string
			for _, m := range ws.Modules {
				ids = append(ids, m.ID)
			}
			fmt.Fprintf(a.err, "assay next: in a workspace, pass a contract path; modules: %s\n", strings.Join(ids, ", "))
			return ExitFindings
		}
		return a.printNext(nextResult{
			State:   "none",
			Summary: "no contract in the registry",
			Allowed: []nextAction{{
				Action:  "contract:new",
				Command: `assay contract new --id <id> --title "..."`,
				Reason:  "a change starts with a declaration, never with code",
			}},
		}, *asJSON)
	}

	if sub := a.appForPath(path); sub != nil {
		return sub.cmdNext(args)
	}

	c, err := contract.Load(path)
	if err != nil {
		fmt.Fprintf(a.err, "assay: %v\n", err)
		return ExitFindings
	}
	rep := a.validateStruct(c, path)
	return a.printNext(buildNext(c, relTo(a.root, path), rep), *asJSON)
}

// optionalContract resolves a contract without failing when the registry is
// empty: that is a legitimate state, not an error.
func (a *app) optionalContract(args []string) (string, bool, error) {
	if len(args) > 1 {
		return "", false, fmt.Errorf("expected at most one contract path")
	}
	if len(args) == 1 {
		cwd, _ := os.Getwd()
		p := args[0]
		if !filepath.IsAbs(p) {
			p = filepath.Join(cwd, p)
		}
		return filepath.Clean(p), false, nil
	}
	paths, err := a.contractPaths(nil, true)
	if err != nil {
		return "", true, nil
	}
	if len(paths) == 1 {
		return paths[0], false, nil
	}
	return "", false, fmt.Errorf("specify a contract path; the registry has %d", len(paths))
}

// buildNext is the state machine as an API. Every action it offers is legal
// right now; everything it blocks says why. A harness does not need to know the
// CLI, only this output.
func buildNext(c *contract.Contract, rel string, rep *contract.Report) nextResult {
	res := nextResult{Contract: c.ID, State: string(c.State)}

	validate := "assay contract validate " + rel + " --strict"
	attest := "assay contract ai-attest " + rel + " --actor <harness/model@rev>"
	approve := "assay contract approve " + rel + " --actor <human> --all-must"
	verify := "assay verify " + rel
	gate := "assay gate " + rel
	diff := "assay contract diff --base <ref> " + rel
	stateCmd := func(to contract.State) string {
		return "assay contract state " + rel + " --to " + string(to)
	}

	if !rep.OK(false) {
		res.Summary = "the contract does not validate; nothing else is legal"
		res.Required = []nextAction{{Action: "validate", Command: validate, Reason: "fix the findings first"}}
		res.Allowed = []nextAction{{Action: "diff", Command: diff, Reason: "the declarative delta still renders"}}
		return res
	}

	switch c.State {
	case contract.StateDraft:
		res.Summary = "draft: nothing here authorises code"
		res.Required = []nextAction{{
			Action: "ai-attest", Command: attest,
			Reason: "record what the machine derived and falsified before asking a human",
		}}
		res.Allowed = []nextAction{
			{Action: "raise", Command: "assay contract raise " + rel + ` --id D1 --question "..."`, Reason: "add a product question for a human"},
			{Action: "diff", Command: diff},
		}
		res.Blocked = []nextAction{
			{Action: "approve", Command: approve, Reason: "a draft must be attested first"},
			{Action: "implement", Reason: "a draft contract authorises no code"},
		}

	case contract.StateInReview:
		res.Summary = "in review: a human must judge the declaration"
		open := contract.OpenDecisions(c)
		for _, d := range open {
			res.Required = append(res.Required, nextAction{
				Action:  "decide",
				Command: "assay contract decide " + rel + " --id " + d.ID + ` --choose "<option>" --by <human>`,
				Reason:  d.Question,
			})
		}
		if len(open) == 0 {
			res.Required = append(res.Required, nextAction{
				Action: "approve", Command: approve,
				Reason: "every decision is answered; the meaning is ready to sign",
			})
		}
		res.Allowed = []nextAction{
			{Action: "raise", Command: "assay contract raise " + rel + ` --id D2 --question "..."`},
			{Action: "diff", Command: diff},
		}
		res.Blocked = []nextAction{
			{Action: "implement", Reason: "no human approval exists yet"},
			{Action: "verify", Command: verify, Reason: "verification requires an approved contract"},
		}

	case contract.StateApproved:
		res.Summary = "approved: the meaning is signed, the evidence is not"
		res.Allowed = []nextAction{
			{Action: "state:implementing", Command: stateCmd(contract.StateImplementing), Reason: "start the implementation"},
			{Action: "verify", Command: verify, Reason: "measure the selected tests"},
			{Action: "diff", Command: diff},
		}
		if hasPassingEvidence(c) {
			res.Required = append(res.Required, nextAction{
				Action: "state:implementing", Command: stateCmd(contract.StateImplementing),
				Reason: "verified is reached through implementing, never directly",
			})
		}
		res.Blocked = []nextAction{
			{Action: "state:verified", Reason: "approved → implementing → verified"},
		}

	case contract.StateImplementing:
		res.Summary = "implementing: evidence decides whether it is done"
		if hasPassingEvidence(c) {
			res.Allowed = []nextAction{
				{Action: "state:verified", Command: stateCmd(contract.StateVerified), Reason: "the recorded evidence passed the tier policy"},
				{Action: "gate", Command: gate},
			}
		} else {
			res.Required = []nextAction{{Action: "verify", Command: verify, Reason: "no passing evidence is recorded"}}
			res.Allowed = []nextAction{{Action: "verify", Command: verify}}
		}
		res.Allowed = append(res.Allowed,
			nextAction{Action: "waive", Command: "assay contract waive " + rel + ` --at <file:line> --reason "..." --by <human>`, Reason: "accept a surviving mutant explicitly"},
			nextAction{Action: "state:approved", Command: stateCmd(contract.StateApproved), Reason: "roll back to approved"},
			nextAction{Action: "diff", Command: diff},
		)

	case contract.StateVerified:
		res.Summary = "verified: evidence passed; reconcile before merging"
		res.Allowed = []nextAction{
			{Action: "gate", Command: gate},
			{Action: "state:reconciled", Command: stateCmd(contract.StateReconciled)},
			{Action: "diff", Command: diff},
		}

	case contract.StateReconciled:
		res.Summary = "reconciled: ready to merge"
		res.Allowed = []nextAction{{Action: "state:merged", Command: stateCmd(contract.StateMerged)}}

	case contract.StateMerged:
		res.Summary = "merged: this change is closed"

	case contract.StateAbandoned:
		res.Summary = "abandoned: this change is closed"
	}

	return res
}

func hasPassingEvidence(c *contract.Contract) bool {
	return c.Verification.Verdict == contract.VerdictPass &&
		c.Verification.Evidence != nil &&
		c.Verification.Evidence.Digest != ""
}

func (a *app) printNext(res nextResult, asJSON bool) int {
	if asJSON {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(res); err != nil {
			fmt.Fprintf(a.err, "assay next: %v\n", err)
			return ExitFindings
		}
		a.out.Write(buf.Bytes())
		return ExitOK
	}

	if res.Contract == "" {
		fmt.Fprintf(a.out, "%s\n", res.Summary)
	} else {
		fmt.Fprintf(a.out, "%s · %s\n\n  %s\n", res.Contract, res.State, res.Summary)
	}

	section := func(title string, list []nextAction) {
		if len(list) == 0 {
			return
		}
		fmt.Fprintf(a.out, "\n  %s\n", title)
		for _, act := range list {
			fmt.Fprintf(a.out, "    %-20s %s\n", act.Action, act.Command)
			if act.Reason != "" {
				fmt.Fprintf(a.out, "    %-20s   %s\n", "", act.Reason)
			}
		}
	}
	section("required", res.Required)
	section("allowed", res.Allowed)
	section("blocked", res.Blocked)

	fmt.Fprintln(a.out)
	return ExitOK
}
