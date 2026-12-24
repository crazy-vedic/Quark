package importkit

import (
	"fmt"
	"sort"
	"strings"

	"github.com/crazy-vedic/quark/internal/fileformat"
)

// DefaultEnvironment is the environment every Quark collection has. Its
// variables apply unless the active environment sets them.
const DefaultEnvironment = "default"

// Finish makes names in the tree valid and unique, sorts folders and
// environments, and reports variables that will not resolve as they did in
// the source app. Precedence needs no check: in Quark, as in Bruno and
// Insomnia, a folder's variables win over the selected environment, which
// wins over the collection's.
func Finish(w *Warnings, root *fileformat.Collection) {
	root.Name = cleanName(root.Name, "Imported")
	finishFolder(w, root)
}

func finishFolder(w *Warnings, c *fileformat.Collection) {
	used := map[string]bool{}
	for _, req := range c.Requests {
		req.Name = unique(cleanName(req.Name, "Request"), used)
	}
	used = map[string]bool{}
	for i := range c.Environments {
		env := &c.Environments[i]
		env.Name = unique(cleanName(env.Name, "Environment"), used)
		checkNested(w, env)
	}
	sort.SliceStable(c.Environments, func(i, j int) bool {
		return c.Environments[i].Name < c.Environments[j].Name
	})
	used = map[string]bool{}
	for _, child := range c.Children {
		child.Name = unique(cleanName(child.Name, "Folder"), used)
		finishFolder(w, child)
	}
	sort.SliceStable(c.Children, func(i, j int) bool {
		return c.Children[i].Name < c.Children[j].Name
	})
}

// cleanName applies the store's rule that "/" separates folders, so names are
// made unique in the form they are saved in.
func cleanName(name, fallback string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, "/", "-"))
	if name == "" {
		return fallback
	}
	return name
}

func unique(name string, used map[string]bool) string {
	candidate := name
	for i := 1; used[candidate]; i++ {
		candidate = fmt.Sprintf("%s (%d)", name, i)
	}
	used[candidate] = true
	return candidate
}

// checkNested reports variables whose value uses another variable: Quark
// inserts values as they are.
func checkNested(w *Warnings, env *fileformat.Environment) {
	for name, value := range env.Vars {
		if HasPlaceholder(value) {
			w.Addf("environment %q: the value of variable %q uses another variable, "+
				"which Quark does not expand; replace it with the final value", env.Name, name)
		}
	}
}
