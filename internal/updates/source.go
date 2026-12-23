package updates

import "context"

// Where quark is published.
const (
	githubRepo  = "crazy-vedic/quark"
	brewTap     = "crazy-vedic/quark"
	packageName = "quark" // brew formula and apt package
	npmPackage  = "@quark-client/quark"
	wingetID    = "Quark.Quark"
)

// Source looks up releases in a package manager or release service.
type Source interface {
	// LatestVersion returns the latest available version, with a "v" prefix.
	LatestVersion(ctx context.Context) (string, error)

	// UpgradeCommand returns the shell command to upgrade.
	UpgradeCommand() string
}

// SourceFor returns the release source for an install channel. A channel
// without a package manager uses GitHub releases.
func SourceFor(channel Channel) Source {
	switch channel {
	case ChannelBrew:
		return NewBrewSource(brewTap, packageName)
	case ChannelApt:
		return NewAptSource(packageName)
	case ChannelWinget:
		return NewWingetSource(wingetID)
	case ChannelNpm:
		return NewNpmSource(npmPackage)
	default:
		return NewGitHubSource(githubRepo)
	}
}

// IsUpdateAvailable reports whether source has a version newer than current,
// and returns the latest version.
func IsUpdateAvailable(ctx context.Context, source Source, current string) (bool, string, error) {
	latest, err := source.LatestVersion(ctx)
	if err != nil {
		return false, "", err
	}
	cmp, err := CompareVersions(latest, current)
	if err != nil {
		return false, "", err
	}
	return cmp > 0, latest, nil
}
