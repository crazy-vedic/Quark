package updates_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/crazy-vedic/quark/internal/updates"
)

func TestAptSource_UpgradeCommand(t *testing.T) {
	source := updates.NewAptSource("quark")
	cmd := source.UpgradeCommand()
	assert.Equal(t, "sudo apt update && sudo apt upgrade quark", cmd)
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
