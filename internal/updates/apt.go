package updates

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// AptSource checks for updates using apt.
type AptSource struct {
	packageName string // "quark"
}

// NewAptSource creates a new apt source.
func NewAptSource(packageName string) *AptSource {
	return &AptSource{packageName: packageName}
}

// LatestVersion gets the latest version from apt.
// Uses `apt-cache policy <package>`.
func (s *AptSource) LatestVersion(ctx context.Context) (string, error) {
	cmd := exec.CommandContext(ctx, "apt-cache", "policy", s.packageName) //nolint:gosec
	output, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("apt-cache policy failed: %w", err)
	}

	// Parse the output for the Candidate line
	// Format:
	//   quark:
	//     Installed: 1.0.0
	//     Candidate: 1.0.1
	// Or:
	//     Candidate: (none)

	for _, line := range strings.Split(string(output), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Candidate:") {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				version := parts[1]
				if version == "(none)" {
					return "", fmt.Errorf("package not in apt lists")
				}
				// Ensure version has v prefix for consistency
				if version[0] != 'v' {
					version = "v" + version
				}
				return version, nil
			}
		}
	}

	return "", fmt.Errorf("could not parse apt-cache output")
}

// IsUpdateAvailable checks if a newer version is available via apt.
func (s *AptSource) IsUpdateAvailable(ctx context.Context, current string) (bool, string, error) {
	latest, err := s.LatestVersion(ctx)
	if err != nil {
		return false, "", err
	}

	cmp, err := CompareVersions(latest, current)
	if err != nil {
		return false, "", err
	}

	if cmp > 0 {
		return true, latest, nil
	}
	return false, latest, nil
}

// UpgradeCommand returns the apt upgrade command.
func (s *AptSource) UpgradeCommand() string {
	return "sudo apt update && sudo apt upgrade quark"
}
