// Package insomnia reads the export files of the Insomnia API client:
// version 4 (JSON or YAML) and version 5 (YAML).
//
// The formats follow Insomnia's own importer. Files are untrusted: size,
// nesting and YAML expansion are limited, and nothing they refer to is read.
package insomnia

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/crazy-vedic/quark/internal/fileformat"
	"github.com/crazy-vedic/quark/internal/importkit"
)

const (
	kindWorkspace   = "workspace"
	kindFolder      = "request_group"
	kindRequest     = "request"
	kindWebSocket   = "websocket_request"
	kindEnvironment = "environment"

	// implicitWorkspace is the parent that Insomnia replaces by the open
	// workspace.
	implicitWorkspace = "__WORKSPACE_ID__"

	vaultKey = "__insomnia_vault"
)

// Result is what an export file holds.
type Result struct {
	Collections []*fileformat.Collection
	Warnings    []string
}

// ReadFile reads the export file at path.
func ReadFile(path string) (*Result, error) {
	data, err := importkit.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Read(data)
}

// Read converts an export file.
func Read(data []byte) (*Result, error) {
	file, err := parse(data)
	if err != nil {
		return nil, err
	}
	im := &importer{}
	var collections []*fileformat.Collection
	switch kind, _, _ := strings.Cut(string(file.Type), "/"); {
	case strings.HasSuffix(kind, ".insomnia.rest") || strings.HasSuffix(kind, ".insomnia"):
		collections, err = im.version5(file)
	case file.ExportFormat == "4":
		collections, err = im.version4(file)
	case file.ExportFormat != "":
		err = errors.New("this Insomnia export format is not supported; " +
			"open the file in a current Insomnia and export it again")
	default:
		err = errors.New("this is not an Insomnia export file (version 4 or 5)")
	}
	if err != nil {
		return nil, err
	}
	for _, c := range collections {
		importkit.Finish(&im.warnings, c)
	}
	return &Result{Collections: collections, Warnings: im.warnings.List()}, nil
}

type importer struct {
	warnings importkit.Warnings
}

func (im *importer) version5(file *export) ([]*fileformat.Collection, error) {
	kind, version, _ := strings.Cut(string(file.Type), "/")
	if version != "5" && !strings.HasPrefix(version, "5.") {
		return nil, errors.New("this version of the Insomnia format is not supported; " +
			"Quark reads version 5")
	}
	switch strings.SplitN(kind, ".", 2)[0] {
	case "collection", "spec":
	case "environment":
		return nil, errOnlyEnvironment
	default:
		return nil, errors.New("the file does not hold a collection of requests")
	}
	root := file.item
	root.Children = file.Collection
	if file.CookieJar != nil {
		root.Cookies = file.CookieJar.Cookies
	}
	if len(file.Certificates) > 0 {
		im.warnings.Addf("collection: client certificates were not imported; " +
			"add them with 'quark client-cert'")
	}
	im.dropped("collection", len(file.TestSuites) > 0, "tests")
	im.dropped("collection", len(file.Spec) > 0, "API specification")
	c, err := im.workspace(&root)
	if err != nil {
		return nil, err
	}
	if file.Environments != nil {
		c.Environments = im.environments(*file.Environments)
	}
	return []*fileformat.Collection{c}, nil
}

// version4 rebuilds the tree of a flat resource list.
func (im *importer) version4(file *export) ([]*fileformat.Collection, error) {
	children := map[text][]*item{}
	known := map[text]bool{implicitWorkspace: true}
	var workspaces []*item
	placed := 0
	for i := range file.Resources {
		r := &file.Resources[i]
		switch r.Kind {
		case kindWorkspace:
			workspaces = append(workspaces, r)
		case kindFolder, kindRequest, kindWebSocket, kindEnvironment:
			if r.ParentID == "" {
				r.ParentID = implicitWorkspace
			}
			children[r.ParentID] = append(children[r.ParentID], r)
			placed++
		case "cookie_jar":
			im.cookies(r.Cookies)
			continue
		default:
			im.skippedResource(r)
			continue
		}
		if r.ID != "" && known[r.ID] {
			return nil, errors.New("two resources have the same _id")
		}
		known[r.ID] = true
	}
	for parent := range children {
		if !known[parent] {
			return nil, errors.New("a resource refers to a parent that is not in the file")
		}
	}
	if len(children[implicitWorkspace]) > 0 {
		workspaces = append(workspaces, &item{ID: implicitWorkspace, Name: "Insomnia"})
	}

	var out []*fileformat.Collection
	for _, w := range workspaces {
		used, err := nest(w, children, 0)
		if err != nil {
			return nil, err
		}
		placed -= used
		var base *environment
		if base, used, err = nestEnvironments(w.ID, children, 0); err != nil {
			return nil, err
		}
		placed -= used
		if w.Scope == "environment" {
			im.warnings.Addf("%q holds only global environments and was not imported; "+
				"add its variables with 'quark env set-global'", string(w.Name))
			continue
		}
		c, err := im.workspace(w)
		if err != nil {
			return nil, err
		}
		if base != nil {
			c.Environments = im.environments(*base)
		}
		out = append(out, c)
	}
	if placed != 0 {
		return nil, errors.New("folders form a loop")
	}
	if len(out) == 0 && len(workspaces) > 0 {
		return nil, errOnlyEnvironment
	}
	if len(out) == 0 {
		return nil, errors.New("the file does not hold a collection of requests")
	}
	return out, nil
}

// nest fills parent.Children and returns how many resources it placed.
func nest(parent *item, children map[text][]*item, depth int) (int, error) {
	if depth > importkit.MaxDepth {
		return 0, errTooDeep
	}
	placed := 0
	for _, child := range children[parent.ID] {
		if child.Kind == kindEnvironment {
			continue
		}
		if child.Kind == kindFolder {
			below, err := nest(child, children, depth+1)
			if err != nil {
				return 0, err
			}
			placed += below
		}
		parent.Children = append(parent.Children, *child)
		placed++
	}
	return placed, nil
}

var errOnlyEnvironment = errors.New("the file holds only a global environment; " +
	"add its variables with 'quark env set-global'")

var errTooDeep = fmt.Errorf("folders are nested more than %d deep", importkit.MaxDepth)

// nestEnvironments returns the base environment below parent, with its sub
// environments, and how many resources it used.
func nestEnvironments(
	parent text,
	children map[text][]*item,
	depth int,
) (*environment, int, error) {
	if depth > importkit.MaxDepth {
		return nil, 0, errors.New("environments are nested too deeply")
	}
	var base *environment
	used := 0
	for _, child := range children[parent] {
		if child.Kind != kindEnvironment {
			continue
		}
		used++
		below, n, err := nestEnvironments(child.ID, children, depth+1)
		if err != nil {
			return nil, 0, err
		}
		used += n
		env := environment{Name: child.Name, Data: child.Data, KVPairData: child.KVPairData}
		if below != nil {
			env.SubEnvironments = below.SubEnvironments
			below.SubEnvironments = nil
			env.SubEnvironments = append(env.SubEnvironments, *below)
		}
		if base == nil {
			base = &env
			continue
		}
		base.SubEnvironments = append(base.SubEnvironments, env.SubEnvironments...)
		env.SubEnvironments = nil
		base.SubEnvironments = append(base.SubEnvironments, env)
	}
	return base, used, nil
}

func (im *importer) skippedResource(r *item) {
	switch r.Kind {
	case "grpc_request", "socketio_request", "mcp_request":
		kind := map[string]string{
			"grpc_request": "gRPC", "socketio_request": "Socket.IO", "mcp_request": "MCP",
		}[r.Kind]
		im.unsupported(fmt.Sprintf("request %q", string(r.Name)), kind)
	case "proto_file", "proto_directory", "socketio_payload":
		// Parts of a request that is already reported.
	case "websocket_payload":
		im.dropped("collection", true, "saved WebSocket messages")
	case "unit_test", "unit_test_suite":
		im.dropped("collection", true, "tests")
	case "api_spec":
		im.dropped("collection", true, "API specification")
	default:
		im.warnings.Addf("collection: %q resources were not imported", r.Kind)
	}
}

func (im *importer) unsupported(owner, kind string) {
	im.warnings.Addf("%s: %s requests are not supported; skipped", owner, kind)
}

// dropped reports a feature that owner has and Quark does not take over.
func (im *importer) dropped(owner string, has bool, feature string) {
	if has {
		im.warnings.Addf("%s: not imported: %s", owner, feature)
	}
}

func (im *importer) cookies(cookies []any) {
	im.dropped("collection", len(cookies) > 0, "saved cookies")
}

func (im *importer) workspace(w *item) (*fileformat.Collection, error) {
	im.cookies(w.Cookies)
	c := &fileformat.Collection{Name: string(w.Name), Description: w.description()}
	return c, im.folder(c, w, "collection", "", nil, 0)
}

func (it *item) description() string {
	if it.Description != "" {
		return string(it.Description)
	}
	return string(it.Meta.Description)
}

// folder fills c from it. dir is the path of the folder, for warnings, and
// inherited holds the names of the headers its parents set.
func (im *importer) folder(
	c *fileformat.Collection,
	it *item,
	owner, dir string,
	inherited map[string]bool,
	depth int,
) error {
	if depth > importkit.MaxDepth {
		return errTooDeep
	}
	im.scripts(owner, it)
	headers := im.fields(owner, it.Headers)
	im.joinedHeaders(owner, headers, inherited)
	c.Headers = importkit.FolderHeaders(&im.warnings, owner, headers)
	if c.Headers == "{}" {
		c.Headers = ""
	}
	auth := im.auth(owner, it.Authentication)
	c.AuthType, c.AuthConfig = auth.Type, auth.Config
	if depth == 0 && auth == importkit.InheritAuth {
		c.AuthType = "" // nothing to inherit from
	}
	if vars := im.variables(owner, it.Environment); len(vars) > 0 {
		c.Environments = []fileformat.Environment{
			{Name: importkit.DefaultEnvironment, Vars: vars},
		}
	}

	below := map[string]bool{}
	for name := range inherited {
		below[name] = true
	}
	for _, h := range headers {
		if !h.Disabled {
			below[strings.ToLower(h.Name)] = true
		}
	}
	children := it.Children
	sort.SliceStable(children, func(i, j int) bool {
		return children[i].sortKey() < children[j].sortKey()
	})
	for i := range children {
		child := &children[i]
		path := dir + string(child.Name)
		if !child.isRequest() {
			sub := &fileformat.Collection{
				Name: string(child.Name), Description: child.description(),
			}
			err := im.folder(sub, child, fmt.Sprintf("folder %q", path), path+"/", below, depth+1)
			if err != nil {
				return err
			}
			c.Children = append(c.Children, sub)
			continue
		}
		req, err := im.request(fmt.Sprintf("request %q", path), child, below)
		if err != nil {
			return err
		}
		if req != nil {
			c.Requests = append(c.Requests, req)
		}
	}
	return nil
}

func (it *item) sortKey() float64 {
	if it.Kind != "" {
		return it.SortKey
	}
	return it.Meta.SortKey
}

func (it *item) isRequest() bool {
	if it.Kind != "" {
		return it.Kind != kindFolder
	}
	return it.URL != nil || it.Method != nil
}

func (im *importer) scripts(owner string, it *item) {
	im.dropped(owner, it.PreRequestScript+it.Scripts.PreRequest != "", "pre-request script")
	im.dropped(owner, it.AfterResponseScript+it.Scripts.AfterResponse != "",
		"after-response script")
}

// joinedHeaders reports a header that a parent folder sets too. Insomnia
// sends both values joined by a comma; in Quark the inner one wins.
func (im *importer) joinedHeaders(
	owner string,
	headers []importkit.Field,
	inherited map[string]bool,
) {
	for _, h := range headers {
		if !h.Disabled && inherited[strings.ToLower(h.Name)] {
			im.warnings.Addf("%s: header %q is also set by a parent folder; Quark sends only "+
				"this value, while Insomnia joins both", owner, h.Name)
		}
	}
}

// environments maps the base environment to the default one, which every
// other environment extends in Quark as in Insomnia.
func (im *importer) environments(base environment) []fileformat.Environment {
	out := []fileformat.Environment{
		im.environment(importkit.DefaultEnvironment, "base environment", base),
	}
	for _, sub := range base.SubEnvironments {
		out = append(out, im.environment(string(sub.Name),
			fmt.Sprintf("environment %q", string(sub.Name)), sub))
	}
	return out
}

func (im *importer) environment(
	name, owner string,
	env environment,
) fileformat.Environment {
	for _, p := range env.KVPairData {
		if p.Enabled != nil && !*p.Enabled {
			im.warnings.Addf("%s: variable %q is disabled and was not imported", owner,
				string(p.Name))
		}
	}
	return fileformat.Environment{Name: name, Vars: im.variables(owner, env.Data)}
}

// variables flattens data. Templates refer to a nested value by its path,
// such as api.key or hosts[0].
func (im *importer) variables(owner string, data map[string]any) map[string]string {
	vars := map[string]string{}
	var add func(name string, value any)
	add = func(name string, value any) {
		switch value := value.(type) {
		case map[string]any:
			for key, v := range value {
				add(name+"."+key, v)
			}
		case []any:
			for i, v := range value {
				add(fmt.Sprintf("%s[%d]", name, i), v)
			}
		default:
			importkit.CheckVariable(&im.warnings, owner, name)
			vars[name] = im.text(owner, variableText(value))
		}
	}
	for name, value := range data {
		if name != vaultKey {
			add(name, value)
			continue
		}
		// The file has only a mask in place of a vault value.
		secrets, _ := value.(map[string]any)
		for secret := range secrets {
			im.warnings.Addf("%s: secret variable %q has no value in the file; "+
				"it was imported empty", owner, "vault."+secret)
			vars["vault."+secret] = ""
		}
	}
	return vars
}
