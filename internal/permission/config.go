// Package permission is clerk's provider-agnostic permission engine.
//
// It loads per-agent TOML profiles, checks operations against them, and
// compiles read constraints into a provider query plus residual
// client-side post-filters. Profiles are the policy layer: they live
// above the agent's write horizon (root-owned, sudo-editable), and
// enforcement happens here, before any provider call.
//
// Enforcement invariant for reads: push constraints down to the
// provider where possible, post-filter the rest client-side, never
// return anything unfiltered. A constraint a provider cannot express at
// all is an error, never a silent widening.
package permission

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"clerk/internal/agent"
	"clerk/internal/clerkerr"

	"github.com/BurntSushi/toml"
)

// Default tier locations. The system tier is the root-owned policy
// tier; the user tier is a dev-mode fallback.
const (
	SystemAgentsDir = "/etc/clerk/agents"
	SystemConfigDir = "/etc/clerk"
)

// Tier names reported for a loaded profile.
const (
	TierSystem = "system" // /etc/clerk/agents — root-owned policy tier
	TierUser   = "user"   // ~/.config/clerk/agents — dev-mode fallback
)

// Profile is one agent's permission profile (a TOML document). The
// permission model is the product; every section is optional in TOML
// and defaults to disabled.
type Profile struct {
	Identity Identity `toml:"identity"`
	Read     Read     `toml:"read"`
	Send     Send     `toml:"send"`
	Draft    Draft    `toml:"draft"`
	Label    Label    `toml:"label"`
	Move     Move     `toml:"move"`
	Archive  Archive  `toml:"archive"`
	Delete   Delete   `toml:"delete"`
}

// Identity names the agent and the accounts it may act against.
// Account access is itself a permission: an agent may only use
// accounts listed here.
type Identity struct {
	Name        string   `toml:"name"`
	Description string   `toml:"description"`
	Accounts    []string `toml:"accounts"`
}

// Read controls message visibility. All constraints are ANDed across
// dimensions; within a dimension, values are ORed (a message matching
// any listed label is visible). Empty lists impose no constraint.
type Read struct {
	Enabled        bool     `toml:"enabled"`
	Labels         []string `toml:"labels"`
	Categories     []string `toml:"categories"`
	UnreadOnly     bool     `toml:"unread_only"`
	Senders        []string `toml:"senders"`
	Recipients     []string `toml:"recipients"`
	SubjectPattern string   `toml:"subject_pattern"`
	NewerThan      string   `toml:"newer_than"` // "30d", "12h", "2w"

	// Parsed at load time; not settable from TOML.
	newerDur  time.Duration
	subjectRE *regexp.Regexp
}

// Send controls sending. Draft is a separate permission: Send does not
// imply read, and draft does not imply send.
type Send struct {
	Enabled          bool     `toml:"enabled"`
	To               []string `toml:"to"`
	Cc               []string `toml:"cc"`
	RequireRecipient bool     `toml:"require_recipient"`
}

// Draft controls creating and editing drafts.
type Draft struct {
	Enabled bool `toml:"enabled"`
}

// Label controls adding and removing labels on messages.
type Label struct {
	Enabled   bool     `toml:"enabled"`
	Allowed   []string `toml:"allowed"`
	CanCreate bool     `toml:"can_create"`
	CanRemove bool     `toml:"can_remove"`
}

// Move controls moving messages between labels/folders.
type Move struct {
	Enabled      bool     `toml:"enabled"`
	Destinations []string `toml:"destinations"`
	Sources      []string `toml:"sources"`
}

// Archive controls archiving messages.
type Archive struct {
	Enabled bool `toml:"enabled"`
}

// Delete controls deletion. Enabling it permits the capability; each
// destructive invocation additionally requires --force at the command
// layer. Enabled is not consent.
type Delete struct {
	Enabled bool `toml:"enabled"`
}

// GlobalConfig is the root-owned global config (/etc/clerk/config.toml).
// It lives above the agent's write horizon, so knobs set here cannot be
// softened by the agent.
type GlobalConfig struct {
	// Strict upgrades the "profile is writable by the current user"
	// warning into a hard refusal.
	Strict bool `toml:"strict"`
}

// Loader finds and validates agent profiles.
type Loader struct {
	// SystemDir is the root-owned policy tier (default /etc/clerk/agents).
	SystemDir string
	// UserDir is the dev-mode fallback (default ~/.config/clerk/agents).
	UserDir string
	// SystemConfigDir holds config.toml (default /etc/clerk).
	SystemConfigDir string
	// Writable reports whether the invoking process can write to a
	// path. Defaults to os.Access(path, os.W_OK); tests override it.
	Writable func(path string) (bool, error)
}

// NewLoader returns a Loader with the default tier locations.
func NewLoader() *Loader {
	home, _ := os.UserHomeDir()
	return &Loader{
		SystemDir:       SystemAgentsDir,
		UserDir:         filepath.Join(home, ".config", "clerk", "agents"),
		SystemConfigDir: SystemConfigDir,
	}
}

// LoadResult is a loaded profile plus load-time metadata the command
// layer reports (which tier the policy came from, any warnings).
type LoadResult struct {
	Profile  *Profile
	Tier     string   // TierSystem or TierUser
	Path     string   // absolute path of the profile file
	Strict   bool     // strict mode was in effect for this load
	Warnings []string // load warnings to surface on stderr
}

// Load finds the profile named name (system tier first, then user
// tier), parses and validates it, and applies the ownership check.
//
//   - unknown name → CodeInvalidInput (a corrected name is the fix)
//   - malformed TOML or failed validation → CodeConfigError
//   - writable profile under strict mode → CodePermissionDenied
//     (exit 2: the agent cannot fix this; report to the human)
//
// A writable profile under non-strict mode loads with a warning in
// LoadResult.Warnings: file ownership is the boundary, and in
// sandboxes where the agent is root the warning keeps clerk usable
// without the sandbox pretending to have root ownership.
func (l *Loader) Load(name string) (*LoadResult, error) {
	if err := validateAgentName(name); err != nil {
		return nil, err
	}
	path, tier, err := l.locate(name)
	if err != nil {
		return nil, err
	}

	var p Profile
	if _, err := toml.DecodeFile(path, &p); err != nil {
		return nil, clerkerr.New(clerkerr.CodeConfigError, "profile %s: %v", path, err)
	}
	if err := p.validate(name); err != nil {
		return nil, err
	}

	strict, err := l.strictMode()
	if err != nil {
		return nil, err
	}

	res := &LoadResult{Profile: &p, Tier: tier, Path: path, Strict: strict}
	writable, err := l.writable(path)
	if err != nil {
		return nil, clerkerr.New(clerkerr.CodeConfigError, "profile %s: %v", path, err)
	}
	if writable {
		msg := fmt.Sprintf("profile %s (tier %s) is writable by the current user — only a human with sudo should modify it", path, tier)
		if strict {
			return nil, clerkerr.PermissionDenied(msg+" — strict mode is enabled, refusing to load", nil)
		}
		res.Warnings = append(res.Warnings, msg)
	}
	return res, nil
}

// locate resolves the profile file in tier order: system, then user.
func (l *Loader) locate(name string) (path, tier string, err error) {
	tiers := []struct {
		tier string
		dir  string
	}{
		{TierSystem, l.SystemDir},
		{TierUser, l.UserDir},
	}
	for _, t := range tiers {
		p := filepath.Join(t.dir, name+".toml")
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, t.tier, nil
		}
	}
	return "", "", agent.ErrProfileMissing(name)
}

// strictMode reads the global config; an absent config is not strict,
// an unreadable-but-present one is a config error.
func (l *Loader) strictMode() (bool, error) {
	path := filepath.Join(l.SystemConfigDir, "config.toml")
	var g GlobalConfig
	if _, err := toml.DecodeFile(path, &g); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, clerkerr.New(clerkerr.CodeConfigError, "global config %s: %v", path, err)
	}
	return g.Strict, nil
}

func (l *Loader) writable(path string) (bool, error) {
	if l.Writable != nil {
		return l.Writable(path)
	}
	// Open for writing without truncating: a side-effect-free
	// writability probe. Permission errors mean "not writable"; any
	// other error is reported.
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		if os.IsPermission(err) {
			return false, nil
		}
		return false, err
	}
	f.Close()
	return true, nil
}

// validate checks cross-field invariants and parses constraint values.
func (p *Profile) validate(name string) error {
	if p.Identity.Name != "" && p.Identity.Name != name {
		return clerkerr.New(clerkerr.CodeConfigError,
			"profile %s: identity.name %q does not match the profile name %q", name, p.Identity.Name, name)
	}
	d, err := ParseDuration(p.Read.NewerThan)
	if err != nil {
		return clerkerr.New(clerkerr.CodeConfigError, "profile %s: read.newer_than: %v", name, err)
	}
	p.Read.newerDur = d
	if p.Read.SubjectPattern != "" {
		re, err := regexp.Compile(p.Read.SubjectPattern)
		if err != nil {
			return clerkerr.New(clerkerr.CodeConfigError,
				"profile %s: read.subject_pattern: invalid regex: %v", name, err)
		}
		p.Read.subjectRE = re
	}
	return nil
}

// validateAgentName rejects names that could escape the tier directory.
func validateAgentName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
		return clerkerr.New(clerkerr.CodeInvalidInput,
			"invalid agent name %q: must be a plain name (no path separators)", name)
	}
	return nil
}

// ParseDuration parses a profile time window such as "30d", "12h", or
// "2w": a positive integer followed by one unit — h (hours), d (days),
// or w (weeks). The empty string means "no constraint" and parses to
// zero.
func ParseDuration(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	if len(s) < 2 {
		return 0, fmt.Errorf("%q: want a positive number plus a unit (e.g. \"30d\", \"12h\", \"2w\")", s)
	}
	n, err := strconv.Atoi(s[:len(s)-1])
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%q: want a positive number plus a unit (e.g. \"30d\", \"12h\", \"2w\")", s)
	}
	switch s[len(s)-1] {
	case 'h':
		return time.Duration(n) * time.Hour, nil
	case 'd':
		return time.Duration(n) * 24 * time.Hour, nil
	case 'w':
		return time.Duration(n) * 7 * 24 * time.Hour, nil
	}
	return 0, fmt.Errorf("%q: unknown unit %q (want h, d, or w)", s, s[len(s)-1:])
}
