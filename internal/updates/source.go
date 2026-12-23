package updates

import "context"

// Source is the interface for checking updates from a package manager or release service.
type Source interface {
	// LatestVersion returns the latest available version.
	// Returns empty string if unavailable.
	LatestVersion(ctx context.Context) (string, error)

	// IsUpdateAvailable checks if a newer version is available.
	// Compares using semver rules.
	IsUpdateAvailable(ctx context.Context, current string) (bool, string, error)

	// UpgradeCommand returns the shell command to upgrade.
	UpgradeCommand() string
}
