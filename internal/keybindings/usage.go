package keybindings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"sync"

	"github.com/crazy-vedic/quark/internal/atomicfile"
)

// UsageFile is the name of the key usage file in the config directory.
const UsageFile = "key-usage.json"

// Usage counts how often each action was used in each hint context
// (context name -> action name -> count). It holds nothing else: no keys, no
// typed text and no request data.
type Usage map[string]map[string]int

// Add counts n more uses of action in context.
func (u Usage) Add(context, action string, n int) {
	if u[context] == nil {
		u[context] = make(map[string]int)
	}
	u[context][action] += n
}

// Merge adds every count of other to u.
func (u Usage) Merge(other Usage) {
	for context, actions := range other {
		for action, n := range actions {
			u.Add(context, action, n)
		}
	}
}

// Clone returns a deep copy of u.
func (u Usage) Clone() Usage {
	out := make(Usage, len(u))
	for context, actions := range u {
		out[context] = maps.Clone(actions)
	}
	return out
}

// usageMu serializes the read-modify-write cycle in AddUsage.
var usageMu sync.Mutex

// LoadUsage reads the usage file in configDir. A missing or damaged file is an
// empty Usage, because the counts only affect the order of hints. Any other
// read failure is returned with an empty Usage.
func LoadUsage(configDir string) (Usage, error) {
	usage := make(Usage)
	raw, err := os.ReadFile(filepath.Join(configDir, UsageFile))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return usage, nil
		}
		return usage, fmt.Errorf("read key usage: %w", err)
	}
	var stored Usage
	if json.Unmarshal(raw, &stored) != nil {
		return usage, nil
	}
	for context, actions := range stored {
		for action, n := range actions {
			if n > 0 {
				usage.Add(context, action, n)
			}
		}
	}
	return usage, nil
}

// AddUsage adds delta to the counts stored in configDir and replaces the file
// atomically. The file is read again first, so two running Quark instances add
// up instead of overwriting each other. An empty delta only waits for a write
// that is already running.
func AddUsage(configDir string, delta Usage) error {
	usageMu.Lock()
	defer usageMu.Unlock()
	if len(delta) == 0 {
		return nil
	}
	usage, err := LoadUsage(configDir)
	if err != nil {
		return err
	}
	usage.Merge(delta)
	data, err := json.MarshalIndent(usage, "", "  ")
	if err != nil {
		return fmt.Errorf("encode key usage: %w", err)
	}
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return fmt.Errorf("save key usage: %w", err)
	}
	path := filepath.Join(configDir, UsageFile)
	if err := atomicfile.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("save key usage: %w", err)
	}
	return nil
}
