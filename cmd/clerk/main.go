package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"clerk/internal/clerkerr"

	"github.com/spf13/cobra"
)

// Global flags shared by all commands.
var (
	flagAgent   string
	flagAccount string
	flagDryRun  bool
	flagLimit   int
	flagPlain   bool
	// flagJSON is accepted as a no-op so agents that reflexively pass
	// --json are not rejected; JSON is the default output.
	flagJSON bool
)

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "clerk",
		Short: "Email CLI for agents, with per-agent permission profiles",
		Long: `clerk wraps email providers (Gmail first) with a client-side,
provider-agnostic permission engine. Each agent acts under a named
profile that constrains what it can do and what it can see, enforced
before any API call. Profiles are root-owned: only a human can change
them.`,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	pf := root.PersistentFlags()
	pf.StringVarP(&flagAgent, "agent", "a", "", "agent profile to act as (default $CLERK_AGENT, else \"default\")")
	pf.StringVar(&flagAccount, "account", "", "account to use; must be allowed by the agent profile")
	pf.BoolVar(&flagDryRun, "dry-run", false, "run permission checks and show what would happen, without acting")
	pf.IntVarP(&flagLimit, "limit", "l", 25, "maximum number of records for list output")
	pf.BoolVar(&flagPlain, "plain", false, "human-oriented text output instead of JSON")
	pf.BoolVar(&flagJSON, "json", false, "JSON output (default; accepted as a no-op)")
	return root
}

func main() {
	root := newRootCmd()
	if err := root.Execute(); err != nil {
		// Structured error document on stdout: data for the agent.
		ce := &clerkerr.Error{}
		if errors.As(err, &ce) {
			// structured clerk error
		} else {
			ce = clerkerr.New(clerkerr.CodeConfigError, "%s", err.Error())
		}
		b, _ := json.Marshal(map[string]any{"error": ce})
		fmt.Fprintln(os.Stdout, string(b))
		os.Exit(clerkerr.ExitCode(ce))
	}
}
