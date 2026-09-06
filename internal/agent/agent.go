// Package agent resolves which agent identity a clerk invocation acts as.
package agent

import (
	"os"

	"clerk/internal/clerkerr"
)

// EnvVar is the environment variable carrying the agent identity.
const EnvVar = "CLERK_AGENT"

// Default is used when neither flag nor env var names an agent.
const Default = "default"

// Resolve returns the agent name for this invocation.
// Precedence: explicit flag > CLERK_AGENT > "default".
// Empty flag falls through to the env var; empty env var falls through
// to the default profile.
func Resolve(flagValue string) (string, error) {
	if flagValue != "" {
		return flagValue, nil
	}
	if v := os.Getenv(EnvVar); v != "" {
		return v, nil
	}
	return Default, nil
}

// ErrProfileMissing is returned (by callers, not Resolve) when the
// resolved agent has no loadable profile.
func ErrProfileMissing(name string) *clerkerr.Error {
	return clerkerr.New(clerkerr.CodeInvalidInput,
		"no profile found for agent %q — check the name or create the profile", name)
}
