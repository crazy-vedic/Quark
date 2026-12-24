// Package bruno converts a Bruno collection directory (.bru files) into a
// Quark collection tree. It reads bruno.json, collection.bru, folder.bru,
// environments/*.bru and every request file; it writes nothing and never
// opens the files that requests refer to.
//
// The directory is untrusted. All reads go through os.Root and symbolic
// links are skipped, so nothing outside the directory is read.
package bruno

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/crazy-vedic/quark/internal/fileformat"
	"github.com/crazy-vedic/quark/internal/importkit"
)

const (
	maxBruSize   = 16 << 20 // one .bru file
	maxTotalSize = 256 << 20
	maxFiles     = 50_000

	configFile     = "bruno.json"
	yamlConfigFile = "opencollection.yml"
	collectionFile = "collection.bru"
	folderFile     = "folder.bru"
	environmentDir = "environments"
	bruExt         = ".bru"
)

// ErrYAMLCollection is returned for a collection in Bruno's OpenCollection
// YAML format, which has no .bru files.
var ErrYAMLCollection = errors.New(
	"this collection uses Bruno's YAML format (opencollection.yml), which is not supported; " +
		"in Bruno, export it as a Postman collection and run 'quark import-postman'",
)

// Result is a converted collection and what could not be mapped.
type Result struct {
	Collection *fileformat.Collection
	Warnings   []string
}

// Read converts the Bruno collection in dir. Any file that cannot be parsed
// fails the whole call, so a caller never saves half a collection.
func Read(dir string) (*Result, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if abs, err = filepath.EvalSymlinks(abs); err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory; pass the folder that holds bruno.json", dir)
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	im := &importer{dir: abs, root: root}
	config, err := im.config()
	if err != nil {
		return nil, err
	}
	im.ignore = config.Ignore

	top := &fileformat.Collection{Name: config.Name}
	if _, err := im.folder(top, ".", 0); err != nil {
		return nil, err
	}
	if top.Environments, err = im.environments(top.Environments); err != nil {
		return nil, err
	}
	importkit.Finish(&im.warnings, top)
	return &Result{Collection: top, Warnings: im.warnings.List()}, nil
}

type importer struct {
	dir      string // absolute, symbolic links resolved
	root     *os.Root
	ignore   []string
	warnings importkit.Warnings
	files    int
	size     int64
}

type brunoConfig struct {
	Name               string          `json:"name"`
	Type               string          `json:"type"`
	Ignore             []string        `json:"ignore"`
	Proxy              json.RawMessage `json:"proxy"`
	ClientCertificates struct {
		Certs []json.RawMessage `json:"certs"`
	} `json:"clientCertificates"`
}

func (im *importer) config() (brunoConfig, error) {
	var config brunoConfig
	// Bruno prefers opencollection.yml when both files exist.
	if _, err := im.root.Lstat(yamlConfigFile); err == nil {
		return config, ErrYAMLCollection
	}
	data, err := im.read(configFile)
	if errors.Is(err, fs.ErrNotExist) {
		return config, errors.New("not a Bruno collection: bruno.json was not found")
	}
	if err != nil {
		return config, err
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return config, fmt.Errorf("%s: %w", configFile, err)
	}
	if config.Type != "" && config.Type != "collection" {
		return config, fmt.Errorf("%s: type must be \"collection\"", configFile)
	}
	if strings.TrimSpace(config.Name) == "" {
		config.Name = filepath.Base(im.dir)
	}
	if len(config.ClientCertificates.Certs) > 0 {
		im.warnings.Addf("collection: client certificates were not imported; " +
			"add them with 'quark client-cert'")
	}
	var proxy struct {
		Enabled any `json:"enabled"`
	}
	// The proxy setting has changed shape between versions; an unknown shape
	// only means that no warning is given.
	if json.Unmarshal(config.Proxy, &proxy) == nil && proxy.Enabled == true {
		im.warnings.Addf("collection: the proxy setting was not imported")
	}
	return config, nil
}

// read returns the content of a regular file inside the collection.
func (im *importer) read(name string) ([]byte, error) {
	info, err := im.root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	im.files++
	if im.files > maxFiles {
		return nil, fmt.Errorf("the collection has more than %d files", maxFiles)
	}
	f, err := im.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := importkit.ReadLimited(f, maxBruSize)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", importkit.Printable(name), err)
	}
	im.size += int64(len(data))
	if im.size > maxTotalSize {
		return nil, fmt.Errorf("the collection is larger than %d MiB", maxTotalSize>>20)
	}
	return data, nil
}

func (im *importer) readBlocks(name string, parse func([]byte) ([]block, error)) ([]block, error) {
	data, err := im.read(name)
	if err != nil {
		return nil, err
	}
	blocks, err := parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", importkit.Printable(name), err)
	}
	return blocks, nil
}

// entries lists dir without ignored names. Symbolic links and special files
// are left out with a warning when they look like part of the collection.
func (im *importer) entries(dir string) ([]fs.DirEntry, error) {
	all, err := fs.ReadDir(im.root.FS(), dir)
	if err != nil {
		return nil, err
	}
	var out []fs.DirEntry
	for _, entry := range all {
		name := path.Join(dir, entry.Name())
		if im.ignored(name) {
			continue
		}
		if !entry.IsDir() && !entry.Type().IsRegular() {
			im.warnings.Addf("%s is a link or a special file and was skipped", name)
			continue
		}
		out = append(out, entry)
	}
	return out, nil
}

// ignored reports whether Bruno leaves name out of the collection.
func (im *importer) ignored(name string) bool {
	if base := path.Base(name); base == "node_modules" || base == ".git" {
		return true
	}
	for _, item := range im.ignore {
		item = strings.Trim(path.Clean(filepath.ToSlash(item)), "/")
		if name == item || strings.HasPrefix(name, item+"/") {
			return true
		}
	}
	return false
}

type sequenced struct {
	seq     float64
	file    string
	request *requestFile
}

// folder fills c from dir and reports whether dir holds any .bru file.
func (im *importer) folder(c *fileformat.Collection, dir string, depth int) (bool, error) {
	if depth > importkit.MaxDepth {
		return false, fmt.Errorf("folders are nested more than %d levels", importkit.MaxDepth)
	}
	entries, err := im.entries(dir)
	if err != nil {
		return false, err
	}
	settings := folderFile
	if dir == "." {
		settings = collectionFile
	}
	found := false
	var requests []sequenced
	for _, entry := range entries {
		name := path.Join(dir, entry.Name())
		switch {
		case entry.IsDir():
			if dir == "." && entry.Name() == environmentDir {
				continue
			}
			child := &fileformat.Collection{Name: entry.Name()}
			ok, err := im.folder(child, name, depth+1)
			if err != nil {
				return false, err
			}
			if ok {
				found = true
				c.Children = append(c.Children, child)
			}
		case path.Ext(entry.Name()) != bruExt:
			continue
		case entry.Name() == settings:
			found = true
			blocks, err := im.readBlocks(name, parseBru)
			if err != nil {
				return false, err
			}
			im.defaults(c, dir, blocks)
		default:
			found = true
			blocks, err := im.readBlocks(name, parseBru)
			if err != nil {
				return false, err
			}
			req := newRequestFile(name, blocks)
			seq, err := strconv.ParseFloat(req.meta["seq"], 64)
			if err != nil {
				seq = 1 // Bruno's default
			}
			requests = append(requests, sequenced{seq: seq, file: name, request: req})
		}
	}
	sort.SliceStable(requests, func(i, j int) bool { return requests[i].seq < requests[j].seq })
	for _, item := range requests {
		req, err := im.request(item.request)
		if err != nil {
			return false, fmt.Errorf("%s: %w", importkit.Printable(item.file), err)
		}
		if req != nil {
			c.Requests = append(c.Requests, req)
		}
	}
	return found, nil
}

// defaults applies collection.bru or folder.bru to c.
func (im *importer) defaults(c *fileformat.Collection, dir string, blocks []block) {
	owner := fmt.Sprintf("folder %q", dir)
	if dir == "." {
		owner = "collection"
	}
	c.AuthType = importkit.InheritAuth.Type
	auth := newAuthBlocks(blocks)
	var headers []importkit.Field
	var skipped []string
	for _, b := range blocks {
		switch b.name {
		case "meta":
			if name := last(b.pairs, "name"); name != "" && dir != "." {
				c.Name = name
			}
		case "headers":
			headers = append(headers, im.fields(owner, b.pairs)...)
		case "vars:pre-request":
			vars := im.variables(owner, b.pairs)
			if len(vars) > 0 {
				c.Environments = []fileformat.Environment{
					{Name: importkit.DefaultEnvironment, Vars: vars},
				}
			}
		case "auth":
			mapped := im.auth(owner, last(b.pairs, "mode"), auth)
			c.AuthType, c.AuthConfig = mapped.Type, mapped.Config
		case "docs":
			c.Description = strings.TrimSpace(b.text)
		default:
			if !strings.HasPrefix(b.name, "auth:") {
				skipped = append(skipped, featureName(b.name))
			}
		}
	}
	c.Headers = importkit.FolderHeaders(&im.warnings, owner, headers)
	im.skippedFeatures(owner, skipped)
}

// skippedFeatures reports features of one file in a single warning.
func (im *importer) skippedFeatures(owner string, names []string) {
	if len(names) == 0 {
		return
	}
	sort.Strings(names)
	im.warnings.Addf("%s: not imported: %s", owner, strings.Join(slices.Compact(names), ", "))
}

func featureName(blockName string) string {
	switch blockName {
	case "script:pre-request":
		return "pre-request script"
	case "script:post-response":
		return "post-response script"
	case "vars:post-response":
		return "post-response variables"
	case "assert":
		return "assertions"
	case "docs":
		return "documentation"
	case "example":
		return "saved examples"
	case "tests":
		return blockName
	}
	return fmt.Sprintf("%q block", blockName)
}

// variables maps "vars" pairs. Switched-off variables are reported.
func (im *importer) variables(owner string, pairs []pair) map[string]string {
	vars := map[string]string{}
	for _, p := range pairs {
		name := strings.TrimPrefix(p.key, "@")
		if name == "" {
			continue
		}
		if p.disabled {
			im.warnings.Addf("%s: variable %q is disabled and was not imported", owner, name)
			continue
		}
		importkit.CheckVariable(&im.warnings, owner, name)
		if slices.Contains(p.annotations, "object") {
			im.warnings.Addf("%s: variable %q is an object; it was imported as text, "+
				"so {{%s.field}} does not work", owner, name, name)
		}
		vars[name] = im.text(owner, p.value)
	}
	return vars
}

type environment struct {
	name    string
	vars    map[string]string
	parents []string
}

// environments reads environments/*.bru and adds them to envs.
func (im *importer) environments(envs []fileformat.Environment) ([]fileformat.Environment, error) {
	info, err := im.root.Lstat(environmentDir)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.IsDir() {
		return envs, nil // a link was already reported by folder
	}
	if err != nil {
		return nil, err
	}
	entries, err := im.entries(environmentDir)
	if err != nil {
		return nil, err
	}
	byName := map[string]*environment{}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() || path.Ext(entry.Name()) != bruExt {
			continue
		}
		blocks, err := im.readBlocks(path.Join(environmentDir, entry.Name()), parseEnv)
		if err != nil {
			return nil, err
		}
		env := im.environment(strings.TrimSuffix(entry.Name(), bruExt), blocks)
		byName[env.name] = env
		names = append(names, env.name)
	}
	resolved := map[string]map[string]string{}
	for _, name := range names {
		vars := im.resolve(byName[name], byName, resolved)
		if name == importkit.DefaultEnvironment && len(envs) > 0 {
			// Quark's default environment already holds the collection
			// variables, which a Bruno environment overrides.
			for key, value := range vars {
				envs[0].Vars[key] = value
			}
			continue
		}
		envs = append(envs, fileformat.Environment{Name: name, Vars: vars})
	}
	return envs, nil
}

func (im *importer) environment(name string, blocks []block) *environment {
	env := &environment{name: name, vars: map[string]string{}}
	owner := fmt.Sprintf("environment %q", name)
	for _, b := range blocks {
		switch b.name {
		case "vars":
			for key, value := range im.variables(owner, b.pairs) {
				env.vars[key] = value
			}
		case "vars:secret":
			for _, item := range b.items {
				key, off := strings.CutPrefix(item, "~")
				if off {
					im.warnings.Addf("%s: variable %q is disabled and was not imported", owner, key)
					continue
				}
				importkit.CheckVariable(&im.warnings, owner, key)
				env.vars[key] = ""
				im.warnings.Addf("%s: secret variable %q has no value in the files; "+
					"it was imported empty", owner, key)
			}
		case "extends":
			env.parents = b.items
		case "color":
		default:
			im.warnings.Addf("%s: %q block was not imported", owner, b.name)
		}
	}
	return env
}

// resolve returns env's variables on top of those it extends. A nil entry in
// done marks an environment that is still being resolved.
func (im *importer) resolve(
	env *environment,
	all map[string]*environment,
	done map[string]map[string]string,
) map[string]string {
	if vars, ok := done[env.name]; ok {
		return vars
	}
	done[env.name] = nil
	vars := map[string]string{}
	for _, name := range env.parents {
		if name == "" {
			continue
		}
		parent := all[name]
		if parent == nil {
			im.warnings.Addf("environment %q: extends %q, which does not exist", env.name, name)
			continue
		}
		inherited := im.resolve(parent, all, done)
		if inherited == nil {
			im.warnings.Addf("environment %q: extending %q forms a loop and was ignored",
				env.name, name)
		}
		for key, value := range inherited {
			vars[key] = value
		}
	}
	for key, value := range env.vars {
		vars[key] = value
	}
	done[env.name] = vars
	return vars
}

func last(pairs []pair, key string) string {
	value := ""
	for _, p := range pairs {
		if p.key == key && !p.disabled {
			value = p.value
		}
	}
	return value
}
