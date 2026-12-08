package commands

import (
	"context"
	"errors"

	"github.com/outplane/cli/internal/config"
	"github.com/outplane/cli/internal/output"
)

func init() {
	register("status", status)
}

// status reports the resolved context and where each part of it came from.
//
// Entirely local, and fast enough to run without thinking about it. Everything
// it reports is a decision the CLI made itself, so there is nothing to ask the
// server. That has a cost worth stating: a token revoked in the console still
// reads as fine here, and announces itself on the next real command. So does
// the organization of a supplied token this machine never stored, which is
// reported as unknown rather than looked up.
//
// It never returns an error for the conditions it exists to describe. Not
// signed in and two inputs that contradict each other are findings, reported
// in fields, with exit 0. A diagnostic that refuses to run when something is
// wrong is useless exactly when it is wanted; `whoami` is the command that
// asserts, and it exits 3.
func status(_ context.Context, req Request) (output.Table, error) {
	cfg := req.CLI.Config

	row := map[string]any{
		"signedIn":        false,
		"orgSlug":         nil,
		"orgId":           nil,
		"orgSource":       nil,
		"tokenSource":     nil,
		"problem":         nil,
		"linkedDirectory": nil,
		"configDirectory": configDir(),
		"version":         req.CLI.Version(),
	}

	if cfg.Link != nil {
		row["linkedDirectory"] = cfg.Link.Path()
	}
	// A link that would not parse still has a path, and naming it is the whole
	// value of this command in that situation: the file is the problem, and the
	// reader needs to know which one.
	var badLink *config.LinkUnreadableError
	if errors.As(cfg.LinkError, &badLink) {
		row["linkedDirectory"] = badLink.Path
	}

	// No credential resolved. The reason is the whole answer, so report it and
	// stop: every field below needs a credential to describe.
	if cfg.OrgError != nil {
		row["problem"] = cfg.OrgError.Error()
		return statusTable(row), nil
	}

	row["signedIn"] = true
	row["orgSlug"] = nilIfEmpty(cfg.OrgSlug.Value)
	row["orgId"] = nilIfEmpty(cfg.OrgID.Value)
	row["orgSource"] = string(cfg.OrgID.Source)
	row["tokenSource"] = string(cfg.Token.Source)

	return statusTable(row), nil
}

func statusTable(row map[string]any) output.Table {
	return output.Table{
		Single: true,
		Columns: []string{
			"signedIn", "orgSlug", "orgId", "orgSource", "tokenSource", "problem",
			"linkedDirectory", "configDirectory", "version",
		},
		Total: 1,
		Rows:  []map[string]any{row},
	}
}

// configDir reports where credentials and preferences live, so that somebody
// debugging can go and look. A failure to resolve it is reported in band rather
// than raised: it is one line of a report, not a reason to abandon the report.
func configDir() string {
	dir, err := config.Dir()
	if err != nil {
		return "unavailable: " + err.Error()
	}
	return dir
}
