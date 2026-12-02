// Package version carries build metadata.
package version

// Version is the released version, overridden at build time with
// -ldflags "-X github.com/ronei-kunkel/assay/internal/version.Version=...".
var Version = "dev"

// Commit is the source revision, set at build time.
var Commit = ""

// String renders "dev" or "0.1.0 (abc1234)".
func String() string {
	if Commit == "" {
		return Version
	}
	if len(Commit) > 7 {
		Commit = Commit[:7]
	}
	return Version + " (" + Commit + ")"
}
