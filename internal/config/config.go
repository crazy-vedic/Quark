// Package config loads and provides Quark's user configuration.
// All fields have sensible defaults; config.toml inside the config dir is optional.
package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/crazy-vedic/quark/internal/atomicfile"
	"github.com/crazy-vedic/quark/internal/keybindings"
)

// Config holds the full application configuration.
type Config struct {
	UI          UI          `toml:"ui"`
	HTTP        HTTP        `toml:"http"`
	Backup      Backup      `toml:"backup"`
	History     History     `toml:"history"`
	Updates     Updates     `toml:"updates"`
	Format      Format      `toml:"format"`
	Keybindings Keybindings `toml:"keybindings"`
}

// Keybindings is re-exported from the keybindings package so the config
// package can stay the single source of truth for TOML decoding.
type Keybindings = keybindings.Keybindings

// UI configures appearance and editing.
type UI struct {
	Theme         string `toml:"theme"`                     // built-in or themes/<name>.toml
	DefaultMethod string `toml:"default_method"`            // GET
	Editor        string `toml:"editor"`                    // empty = $EDITOR, fallback vim
	Pager         string `toml:"pager"`                     // empty = $PAGER, fallback less or more
	LastRequestID string `toml:"last_request_id,omitempty"` // last request opened in the TUI
	// OpenTabs lists the saved requests open in TUI tabs, in tab order. It is
	// empty with a single tab.
	OpenTabs []string `toml:"open_tabs,omitempty"`
	// TrackKeyUsage counts the shortcuts used in the TUI, in key-usage.json in
	// the config dir, so that the key hints show the most used ones first.
	TrackKeyUsage bool `toml:"track_key_usage"`
	// Pane sizes the user chose in the TUI; 0 means the default size. The
	// shares are fractions of a height, so they carry over between terminals.
	SidebarWidth int     `toml:"sidebar_width,omitempty"` // columns, side-by-side layout
	SidebarShare float64 `toml:"sidebar_share,omitempty"` // height share, stacked layout
	RequestShare float64 `toml:"request_share,omitempty"` // request pane's share of request + response
}

// PaneSizes is the user's pane size preference. The zero value is the default.
type PaneSizes struct {
	SidebarWidth int
	SidebarShare float64
	RequestShare float64
}

// PaneSizes returns the pane sizes set in config.toml.
func (u UI) PaneSizes() PaneSizes {
	return PaneSizes{
		SidebarWidth: u.SidebarWidth,
		SidebarShare: u.SidebarShare,
		RequestShare: u.RequestShare,
	}
}

// HTTP configures request defaults. CookieJar, when true, keeps cookies set by
// responses for the life of the TUI process and sends them on later requests.
// The jar is never written to disk.
type HTTP struct {
	Timeout         duration `toml:"timeout"`
	FollowRedirects bool     `toml:"follow_redirects"`
	MaxRedirects    int      `toml:"max_redirects"`
	CookieJar       bool     `toml:"cookie_jar"`
	// MaxDownload caps the size of one response body. 0 means no limit.
	MaxDownload        ByteSize            `toml:"max_download"`
	ClientCertificates []ClientCertificate `toml:"client_certificates"`
}

// ClientCertificate configures TLS identity and trust material for one host.
// PasswordEnv is preferred for deployments because it keeps the secret out of
// config.toml. Password is supported for interactive TUI setup.
type ClientCertificate struct {
	Host        string `toml:"host"`
	File        string `toml:"file"`
	Type        string `toml:"type,omitempty"`
	KeyFile     string `toml:"key_file,omitempty"`
	CAFile      string `toml:"ca_file,omitempty"`
	Password    string `toml:"password,omitempty"`
	PasswordEnv string `toml:"password_env,omitempty"`
}

// Backup configures auto-backup behaviour.
type Backup struct {
	AutoBackup bool `toml:"auto_backup"`
	KeepLast   int  `toml:"keep_last"`
}

// DefaultHistoryKeepLast is how many executions per request history keeps
// unless config.toml sets [history] keep_last.
const DefaultHistoryKeepLast = 50

// History configures execution history retention.
type History struct {
	// KeepLast is how many executions to keep per request. Older ones are
	// deleted after each run. Zero or less keeps every execution.
	KeepLast int `toml:"keep_last"`
}

// Updates configures version checking and self-update behavior.
type Updates struct {
	Check             bool     `toml:"check"`
	CheckInterval     duration `toml:"check_interval"`
	RetryAfterFailure duration `toml:"retry_after_failure"`
	Timeout           duration `toml:"timeout"`
}

// Format configures formatting behavior for request bodies.
type Format struct {
	JSONOnSave bool `toml:"json_on_save"`
}

// duration is a TOML-decodable wrapper for time.Duration.
type duration struct{ time.Duration }

func (d *duration) UnmarshalText(text []byte) error {
	var err error
	d.Duration, err = time.ParseDuration(string(text))
	return err
}

// ByteSize is a TOML-decodable size in bytes. It accepts a non-negative
// integer (bytes) or a string such as "512", "64KB", "100MiB" or "1GB".
// Units are case-insensitive multiples of 1024: B, KB/KiB, MB/MiB, GB/GiB.
type ByteSize int64

// UnmarshalTOML implements toml.Unmarshaler.
func (b *ByteSize) UnmarshalTOML(value any) error {
	switch v := value.(type) {
	case int64:
		if v < 0 {
			return fmt.Errorf("size %d must not be negative", v)
		}
		*b = ByteSize(v)
		return nil
	case string:
		n, err := parseByteSize(v)
		if err != nil {
			return err
		}
		*b = ByteSize(n)
		return nil
	default:
		return fmt.Errorf("size must be an integer or a string like \"1GB\", got %T", value)
	}
}

func parseByteSize(raw string) (int64, error) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	units := []struct {
		suffix string
		mult   int64
	}{
		{"KIB", 1 << 10}, {"MIB", 1 << 20}, {"GIB", 1 << 30},
		{"KB", 1 << 10}, {"MB", 1 << 20}, {"GB", 1 << 30},
		{"B", 1},
	}
	mult := int64(1)
	for _, u := range units {
		if strings.HasSuffix(s, u.suffix) {
			s = strings.TrimSpace(strings.TrimSuffix(s, u.suffix))
			mult = u.mult
			break
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("invalid size %q (use bytes or a unit: KB, MB, GB)", raw)
	}
	if n > math.MaxInt64/mult {
		return 0, fmt.Errorf("size %q is too large", raw)
	}
	return n * mult, nil
}

// Default returns a Config populated with safe defaults.
// configDir is the directory where config.toml and the DB are stored.
func Default(configDir string) Config {
	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = "vim"
	}
	return Config{
		UI: UI{
			Theme:         "auto",
			DefaultMethod: "GET",
			Editor:        editor,
			Pager:         os.Getenv("PAGER"),
			TrackKeyUsage: true,
		},
		HTTP: HTTP{
			Timeout:         duration{30 * time.Second},
			FollowRedirects: true,
			MaxRedirects:    10,
			MaxDownload:     1 << 30,
		},
		Backup: Backup{
			AutoBackup: true,
			KeepLast:   10,
		},
		History: History{
			KeepLast: DefaultHistoryKeepLast,
		},
		Updates: Updates{
			Check:             true,
			CheckInterval:     duration{12 * time.Hour},
			RetryAfterFailure: duration{1 * time.Hour},
			Timeout:           duration{10 * time.Second},
		},
		Format: Format{
			JSONOnSave: true,
		},
		Keybindings: keybindings.DefaultKeybindings(),
	}
}

// Load reads configDir/config.toml and merges only the explicitly-set fields
// onto the defaults. Absent fields retain their defaults; this avoids the
// zero-value override problem for booleans (FollowRedirects, AutoBackup).
func Load(configDir string) (Config, error) {
	cfg, _, err := LoadWithWarnings(configDir)
	return cfg, err
}

// LoadWithWarnings is Load that also returns one warning per key in
// config.toml that Quark does not recognise (typos, removed settings). Those
// keys are ignored, so warnings never stop loading. Values that fail Validate
// are an error.
func LoadWithWarnings(configDir string) (Config, []string, error) {
	cfg := Default(configDir)

	path := filepath.Join(configDir, "config.toml")

	// Decode into an override struct, then merge only defined keys via MetaData.
	var override Config
	md, err := toml.DecodeFile(path, &override)
	if err != nil {
		// File absent — not an error.
		if errors.Is(err, fs.ErrNotExist) {
			return cfg, nil, nil
		}
		// Name the file: the TOML error alone ("line 2: ...") does not say
		// which file is broken.
		return cfg, nil, fmt.Errorf("%s: %w", path, err)
	}

	// Merge only fields that the user explicitly set in their config.toml.
	if md.IsDefined("ui", "theme") {
		cfg.UI.Theme = override.UI.Theme
	}
	if md.IsDefined("ui", "default_method") {
		cfg.UI.DefaultMethod = override.UI.DefaultMethod
	}
	if md.IsDefined("ui", "editor") {
		cfg.UI.Editor = override.UI.Editor
	}
	if md.IsDefined("ui", "pager") && override.UI.Pager != "" {
		cfg.UI.Pager = override.UI.Pager
	}
	if md.IsDefined("ui", "last_request_id") {
		cfg.UI.LastRequestID = override.UI.LastRequestID
	}
	if md.IsDefined("ui", "open_tabs") {
		cfg.UI.OpenTabs = override.UI.OpenTabs
	}
	if md.IsDefined("ui", "track_key_usage") {
		cfg.UI.TrackKeyUsage = override.UI.TrackKeyUsage
	}
	if md.IsDefined("ui", "sidebar_width") {
		cfg.UI.SidebarWidth = override.UI.SidebarWidth
	}
	if md.IsDefined("ui", "sidebar_share") {
		cfg.UI.SidebarShare = override.UI.SidebarShare
	}
	if md.IsDefined("ui", "request_share") {
		cfg.UI.RequestShare = override.UI.RequestShare
	}
	if md.IsDefined("http", "timeout") {
		cfg.HTTP.Timeout = override.HTTP.Timeout
	}
	if md.IsDefined("http", "follow_redirects") {
		cfg.HTTP.FollowRedirects = override.HTTP.FollowRedirects
	}
	if md.IsDefined("http", "max_redirects") {
		cfg.HTTP.MaxRedirects = override.HTTP.MaxRedirects
	}
	if md.IsDefined("http", "cookie_jar") {
		cfg.HTTP.CookieJar = override.HTTP.CookieJar
	}
	if md.IsDefined("http", "max_download") {
		cfg.HTTP.MaxDownload = override.HTTP.MaxDownload
	}
	if md.IsDefined("http", "client_certificates") {
		cfg.HTTP.ClientCertificates = override.HTTP.ClientCertificates
	}
	if md.IsDefined("backup", "auto_backup") {
		cfg.Backup.AutoBackup = override.Backup.AutoBackup
	}
	if md.IsDefined("backup", "keep_last") {
		cfg.Backup.KeepLast = override.Backup.KeepLast
	}
	if md.IsDefined("history", "keep_last") {
		cfg.History.KeepLast = override.History.KeepLast
	}
	if md.IsDefined("updates", "check") {
		cfg.Updates.Check = override.Updates.Check
	}
	if md.IsDefined("updates", "check_interval") {
		cfg.Updates.CheckInterval = override.Updates.CheckInterval
	}
	if md.IsDefined("updates", "retry_after_failure") {
		cfg.Updates.RetryAfterFailure = override.Updates.RetryAfterFailure
	}
	if md.IsDefined("updates", "timeout") {
		cfg.Updates.Timeout = override.Updates.Timeout
	}
	if md.IsDefined("format", "json_on_save") {
		cfg.Format.JSONOnSave = override.Format.JSONOnSave
	}
	if md.IsDefined("keybindings") {
		cfg.Keybindings = mergeKeybindings(cfg.Keybindings, override.Keybindings)
		// Migrate the old default where collection deletion used "d". The
		// request-delete binding is new, so an old config has no explicit
		// request_delete field and can safely adopt the split defaults.
		if md.IsDefined("keybindings", "sidebar_delete") &&
			!md.IsDefined("keybindings", "request_delete") &&
			override.Keybindings.SidebarDelete == "d" {
			cfg.Keybindings.SidebarDelete = "D"
		}
		if md.IsDefined("keybindings", "import_curl") &&
			!md.IsDefined("keybindings", "sidebar_import_postman") &&
			override.Keybindings.ImportCurl == "I" {
			cfg.Keybindings.ImportCurl = "i"
		}
	}

	if err := cfg.Validate(); err != nil {
		return cfg, nil, fmt.Errorf("%s: %w", path, err)
	}

	var warnings []string
	for _, key := range md.Undecoded() {
		warnings = append(warnings,
			fmt.Sprintf("%s: unknown setting %q is ignored", path, key.String()))
	}
	return cfg, warnings, nil
}

// WriteWarnings prints each warning from LoadWithWarnings on its own line.
func WriteWarnings(w io.Writer, warnings []string) {
	for _, msg := range warnings {
		fmt.Fprintf(w, "quark: warning: %s\n", msg)
	}
}

// Validate reports values that cannot work and returns all of them joined, so
// the user can fix every problem in one pass.
//
// A zero http.timeout is valid and means no timeout. The update-check durations
// must be positive: zero would re-check on every launch, and a zero
// updates.timeout would fail every check at once. max_redirects = 0 means
// redirects are not followed, and keep_last = 0 keeps no backups; both are
// accepted.
func (c Config) Validate() error {
	var errs []error
	if !validMethod(c.UI.DefaultMethod) {
		errs = append(errs,
			fmt.Errorf("ui.default_method: %q is not an HTTP method", c.UI.DefaultMethod))
	}
	if c.UI.SidebarWidth < 0 {
		errs = append(errs, fmt.Errorf(
			"ui.sidebar_width: must not be negative, got %d (use 0 for the default)",
			c.UI.SidebarWidth))
	}
	for _, s := range []struct {
		key   string
		share float64
	}{
		{"ui.sidebar_share", c.UI.SidebarShare},
		{"ui.request_share", c.UI.RequestShare},
	} {
		if !(s.share >= 0 && s.share < 1) { // also rejects NaN
			errs = append(errs, fmt.Errorf(
				"%s: must be at least 0 and below 1, got %v (use 0 for the default)",
				s.key, s.share))
		}
	}
	if c.HTTP.Timeout.Duration < 0 {
		errs = append(errs, fmt.Errorf(
			"http.timeout: must not be negative, got %s (use \"0s\" for no timeout)",
			c.HTTP.Timeout.Duration))
	}
	if c.HTTP.MaxRedirects < 0 {
		errs = append(errs, fmt.Errorf(
			"http.max_redirects: must not be negative, got %d", c.HTTP.MaxRedirects))
	}
	if c.Backup.KeepLast < 0 {
		errs = append(errs, fmt.Errorf(
			"backup.keep_last: must not be negative, got %d", c.Backup.KeepLast))
	}
	positive := []struct {
		key string
		d   time.Duration
	}{
		{"updates.check_interval", c.Updates.CheckInterval.Duration},
		{"updates.retry_after_failure", c.Updates.RetryAfterFailure.Duration},
		{"updates.timeout", c.Updates.Timeout.Duration},
	}
	for _, p := range positive {
		if p.d <= 0 {
			errs = append(errs, fmt.Errorf("%s: must be greater than zero, got %s", p.key, p.d))
		}
	}
	return errors.Join(errs...)
}

// validMethod reports whether s is a non-empty HTTP method token (RFC 9110
// section 9.1). Custom methods are allowed, so the set is not fixed.
func validMethod(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		case strings.ContainsRune("!#$%&'*+-.^_`|~", r):
		default:
			return false
		}
	}
	return true
}

// saveMu serializes the read-modify-write cycles below. The TUI runs some
// saves in background commands, so two of them must not interleave and drop
// each other's changes.
var saveMu sync.Mutex

// SaveLastRequestID persists the request opened most recently in the TUI,
// preserving all other config.toml sections and values.
func SaveLastRequestID(configDir, requestID string) error {
	return updateConfig(configDir, func(c *configChange) {
		if requestID == "" {
			c.deleteKey("ui", "last_request_id")
		} else {
			c.setString(requestID, "ui", "last_request_id")
		}
	})
}

// SaveOpenTabs persists the requests open in TUI tabs and the one being shown,
// preserving all other config.toml sections and values. An empty activeID
// leaves the stored last request unchanged.
func SaveOpenTabs(configDir string, requestIDs []string, activeID string) error {
	return updateConfig(configDir, func(c *configChange) {
		if len(requestIDs) == 0 {
			c.deleteKey("ui", "open_tabs")
		} else {
			c.setStrings(requestIDs, "ui", "open_tabs")
		}
		if activeID != "" {
			c.setString(activeID, "ui", "last_request_id")
		}
	})
}

// mergeKeybindings copies non-empty fields from src into dst.
func mergeKeybindings(dst, src keybindings.Keybindings) keybindings.Keybindings {
	v := reflect.ValueOf(&dst).Elem()
	s := reflect.ValueOf(src)
	for i := 0; i < v.NumField(); i++ {
		if s.Field(i).String() != "" {
			v.Field(i).SetString(s.Field(i).String())
		}
	}
	return dst
}

// SaveKeybindings rewrites the [keybindings] table of configDir/config.toml,
// preserving all other sections, comments and key order.
func SaveKeybindings(configDir string, binds keybindings.Keybindings) error {
	return updateConfig(configDir, func(c *configChange) {
		want := make(map[string]bool)
		v := reflect.ValueOf(binds)
		t := v.Type()
		for i := 0; i < v.NumField(); i++ {
			key := t.Field(i).Tag.Get("toml")
			val := v.Field(i).String()
			if key != "" && val != "" {
				want[key] = true
				c.setString(val, "keybindings", key)
			}
		}
		// The table is replaced as a whole: drop keys the struct no longer has.
		if old, ok := c.doc["keybindings"].(map[string]any); ok {
			for key := range old {
				if !want[key] {
					c.deleteKey("keybindings", key)
				}
			}
		}
	})
}

// SaveTheme updates only [ui].theme. It refuses malformed existing config and
// writes a temporary file before replacement so a failed encode cannot truncate
// a working configuration containing credentials or keybindings.
func SaveTheme(configDir, name string) error {
	return updateConfig(configDir, func(c *configChange) {
		c.setString(name, "ui", "theme")
	})
}

// SavePaneSizes updates only the pane sizes in [ui]. A size of 0 removes its
// key, so resetting leaves nothing behind.
func SavePaneSizes(configDir string, sizes PaneSizes) error {
	return updateConfig(configDir, func(c *configChange) {
		if sizes.SidebarWidth == 0 {
			c.deleteKey("ui", "sidebar_width")
		} else {
			c.setNumber(int64(sizes.SidebarWidth), strconv.Itoa(sizes.SidebarWidth),
				"ui", "sidebar_width")
		}
		for _, s := range []struct {
			key   string
			share float64
		}{
			{"sidebar_share", sizes.SidebarShare},
			{"request_share", sizes.RequestShare},
		} {
			if s.share == 0 {
				c.deleteKey("ui", s.key)
			} else {
				c.setNumber(s.share, strconv.FormatFloat(s.share, 'f', -1, 64), "ui", s.key)
			}
		}
	})
}

// SaveClientCertificates writes only the HTTP client_certificates setting,
// preserving all other sections in config.toml.
func SaveClientCertificates(configDir string, certs []ClientCertificate) error {
	entries := make([][]field, 0, len(certs))
	for _, cert := range certs {
		entry := []field{{"host", cert.Host}, {"file", cert.File}}
		for _, f := range []field{
			{"type", cert.Type},
			{"key_file", cert.KeyFile},
			{"ca_file", cert.CAFile},
			{"password", cert.Password},
			{"password_env", cert.PasswordEnv},
		} {
			if f.value != "" {
				entry = append(entry, f)
			}
		}
		entries = append(entries, entry)
	}
	return updateConfig(configDir, func(c *configChange) {
		c.setArrayTable(entries, "http", "client_certificates")
	})
}

// configChange applies one saver's edits twice: to the decoded document, which
// is what config.toml must decode to afterwards, and to the file's text, which
// keeps the user's comments and formatting.
type configChange struct {
	doc  map[string]any
	text *tomlEdit
}

// table returns the decoded table at path, creating it if needed.
func (c *configChange) table(path []string) map[string]any {
	t := c.doc
	for _, k := range path {
		next, ok := t[k].(map[string]any)
		if !ok {
			next = make(map[string]any)
			t[k] = next
		}
		t = next
	}
	return t
}

func (c *configChange) setString(value string, path ...string) {
	t := c.table(path[:len(path)-1])
	key := path[len(path)-1]
	if old, ok := t[key].(string); ok && old == value {
		return // unchanged: keep the user's quoting style
	}
	t[key] = value
	c.text.setString(path, value)
}

func (c *configChange) setStrings(values []string, path ...string) {
	list := make([]any, len(values))
	for i, v := range values {
		list[i] = v
	}
	t := c.table(path[:len(path)-1])
	key := path[len(path)-1]
	if reflect.DeepEqual(t[key], list) {
		return // unchanged: keep the user's layout
	}
	t[key] = list
	c.text.setStrings(path, values)
}

// setNumber sets path to value, an int64 or float64; literal is its TOML form.
func (c *configChange) setNumber(value any, literal string, path ...string) {
	t := c.table(path[:len(path)-1])
	key := path[len(path)-1]
	if t[key] == value {
		return
	}
	t[key] = value
	c.text.setLiteral(path, literal)
}

func (c *configChange) deleteKey(path ...string) {
	t := c.table(path[:len(path)-1])
	key := path[len(path)-1]
	if _, ok := t[key]; !ok {
		return
	}
	delete(t, key)
	c.text.deleteKey(path)
}

// setArrayTable replaces the array of tables at path. An empty list removes it.
func (c *configChange) setArrayTable(entries [][]field, path ...string) {
	t := c.table(path[:len(path)-1])
	key := path[len(path)-1]
	if len(entries) == 0 {
		delete(t, key)
	} else {
		list := make([]map[string]any, len(entries))
		for i, entry := range entries {
			list[i] = make(map[string]any, len(entry))
			for _, f := range entry {
				list[i][f.key] = f.value
			}
		}
		t[key] = list
	}
	c.text.setArrayTable(path, entries)
}

// updateConfig reads config.toml, applies change and writes the result
// atomically and owner-only (it can hold certificate passwords; see
// atomicfile.Write). Only the changed keys are rewritten, so comments and
// order are kept. If the edited text does not decode to the expected document
// (a layout the line editor does not handle, such as a table defined by dotted
// keys), the whole document is re-encoded instead.
func updateConfig(configDir string, change func(*configChange)) error {
	saveMu.Lock()
	defer saveMu.Unlock()
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(configDir, "config.toml")
	raw, doc, err := readConfigDoc(path)
	if err != nil {
		return err
	}
	c := &configChange{doc: doc, text: newTOMLEdit(raw)}
	change(c)

	edited := c.text.String()
	if !decodesTo(edited, doc) {
		var b strings.Builder
		if err := toml.NewEncoder(&b).Encode(doc); err != nil {
			return fmt.Errorf("encode config.toml: %w", err)
		}
		edited = b.String()
	}
	return atomicfile.Write(path, 0o600, func(w io.Writer) error {
		_, err := io.WriteString(w, edited)
		return err
	})
}

// decodesTo reports whether text is valid TOML that decodes to the same values
// as doc. Both sides go through one encode/decode so their Go types match.
// Empty tables are ignored: a table left with no keys needs no header.
func decodesTo(text string, doc map[string]any) bool {
	var b strings.Builder
	if err := toml.NewEncoder(&b).Encode(doc); err != nil {
		return false
	}
	want, got := map[string]any{}, map[string]any{}
	if _, err := toml.Decode(b.String(), &want); err != nil {
		return false
	}
	if _, err := toml.Decode(text, &got); err != nil {
		return false
	}
	pruneEmptyTables(want)
	pruneEmptyTables(got)
	return reflect.DeepEqual(want, got)
}

// pruneEmptyTables removes tables that hold no values, at any depth.
func pruneEmptyTables(table map[string]any) {
	for key, value := range table {
		if child, ok := value.(map[string]any); ok {
			pruneEmptyTables(child)
			if len(child) == 0 {
				delete(table, key)
			}
		}
	}
}

// readConfigDoc loads config.toml as text and as a generic document so a saver
// can change one key and keep the rest. A missing file is an empty document.
// Any other read error and any parse error is returned: carrying on with an
// empty document would overwrite the user's settings with a single section.
func readConfigDoc(path string) (string, map[string]any, error) {
	doc := make(map[string]any)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", doc, nil
		}
		return "", nil, fmt.Errorf("read config.toml: %w", err)
	}
	if _, err := toml.Decode(string(raw), &doc); err != nil {
		return "", nil, fmt.Errorf("decode config.toml: %w", err)
	}
	return string(raw), doc, nil
}

// Timeout returns the configured HTTP timeout as time.Duration.
func (c Config) Timeout() time.Duration { return c.HTTP.Timeout.Duration }

// MaxDownload returns the response body size limit in bytes (0 = unlimited).
func (c Config) MaxDownload() int64 { return int64(c.HTTP.MaxDownload) }

// BackupDir returns the default backup directory path.
func (c Config) BackupDir(dataDir string) string {
	return filepath.Join(dataDir, "backup")
}
