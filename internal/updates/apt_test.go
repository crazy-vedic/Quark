package updates_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/updates"
)

func TestAptSource_UpgradeCommand(t *testing.T) {
	source := updates.NewAptSource("quark")
	cmd := source.UpgradeCommand()
	assert.Equal(t, "sudo apt update && sudo apt upgrade quark", cmd)
}

func TestAptSource_DowngradeWarning(t *testing.T) {
	source := updates.NewAptSource("quark")
	warning := source.DowngradeWarning("2.0.0", "1.5.0")
	assert.Contains(t, warning, "downgrading")
	assert.Contains(t, warning, "2.0.0")
	assert.Contains(t, warning, "1.5.0")
}

func TestAptSource_Interface_Compliance(t *testing.T) {
	// Verify AptSource implements the Source interface
	var _ updates.Source = (*updates.AptSource)(nil)
}

func TestNewAptSource(t *testing.T) {
	source := updates.NewAptSource("quark")
	assert.NotNil(t, source)
	assert.NotEmpty(t, source.UpgradeCommand())
}

func TestParseAptPolicyOutput(t *testing.T) {
	installed, candidate, err := updates.ParseAptPolicyOutput(
		"quark:\n  Installed: 1.0.0\n  Candidate: 1.2.3\n")
	require.NoError(t, err)
	assert.Equal(t, "1.0.0", installed)
	assert.Equal(t, "1.2.3", candidate)

	_, _, err = updates.ParseAptPolicyOutput("quark:\n  Candidate: 1.2.3\n")
	require.ErrorContains(t, err, "installed version not found")

	_, _, err = updates.ParseAptPolicyOutput("quark:\n  Installed: 1.0.0\n")
	require.ErrorContains(t, err, "candidate version not found")
}
