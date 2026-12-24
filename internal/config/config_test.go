package config_test

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/crazy-vedic/quark/internal/config"
	"github.com/crazy-vedic/quark/internal/keybindings"
)

func TestDefault_HasSensibleValues(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default(dir)

	assert.Equal(t, "auto", cfg.UI.Theme)
	assert.Equal(t, "GET", cfg.UI.DefaultMethod)
	assert.Equal(t, 30*time.Second, cfg.Timeout())
	assert.True(t, cfg.HTTP.FollowRedirects)
	assert.Equal(t, 10, cfg.Backup.KeepLast)
	assert.True(t, cfg.Backup.AutoBackup)
	assert.True(t, cfg.Format.JSONOnSave, "json_on_save defaults to true")
	assert.Equal(t, int64(1<<30), cfg.MaxDownload(), "max_download defaults to 1 GiB")
	assert.Equal(t, 50, cfg.History.KeepLast, "history keeps 50 runs per request by default")
}

func TestLoad_TrackKeyUsage(t *testing.T) {
	for name, tc := range map[string]struct {
		content string
		want    bool
	}{
		"omitted": {content: "[ui]\ntheme = \"dark\"\n", want: true},
		"on":      {content: "[ui]\ntrack_key_usage = true\n", want: true},
		"off":     {content: "[ui]\ntrack_key_usage = false\n", want: false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(
				filepath.Join(dir, "config.toml"), []byte(tc.content), 0o600,
			))
			cfg, warnings, err := config.LoadWithWarnings(dir)
			require.NoError(t, err)
			assert.Empty(t, warnings)
			assert.Equal(t, tc.want, cfg.UI.TrackKeyUsage)
		})
	}
}

func TestLoad_HistoryKeepLast(t *testing.T) {
	for name, tc := range map[string]struct {
		content string
		want    int
	}{
		"omitted":   {content: "[ui]\ntheme = \"dark\"\n", want: config.DefaultHistoryKeepLast},
		"set":       {content: "[history]\nkeep_last = 7\n", want: 7},
		"keep all":  {content: "[history]\nkeep_last = 0\n", want: 0},
		"no config": {want: config.DefaultHistoryKeepLast},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.content != "" {
				require.NoError(t, os.WriteFile(
					filepath.Join(dir, "config.toml"), []byte(tc.content), 0o600,
				))
			}
			cfg, err := config.Load(dir)
			require.NoError(t, err)
			assert.Equal(t, tc.want, cfg.History.KeepLast)
		})
	}
}

func TestLoad_MissingFile_ReturnsDefaults(t *testing.T) {
	dir := t.TempDir()

	cfg, err := config.Load(dir)
	require.NoError(t, err)
	assert.Equal(t, 30*time.Second, cfg.Timeout())
}

func TestLoad_CookieJarIsOffByDefaultAndCanBeEnabled(t *testing.T) {
	dir := t.TempDir()
	cfg, err := config.Load(dir)
	require.NoError(t, err)
	assert.False(t, cfg.HTTP.CookieJar, "the session cookie jar is opt-in")

	require.NoError(t, os.WriteFile(
		filepath.Join(dir, "config.toml"),
		[]byte("[http]\ncookie_jar = true\n"), 0o600,
	))
	cfg, err = config.Load(dir)
	require.NoError(t, err)
	assert.True(t, cfg.HTTP.CookieJar)
	assert.True(t, cfg.HTTP.FollowRedirects, "other http defaults are kept")
}

func TestLoad_PagerSettingThenEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PAGER", "from-env")
	load := func(content string) string {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "config.toml"), []byte(content), 0o600))
		cfg, warnings, err := config.LoadWithWarnings(dir)
		require.NoError(t, err)
		assert.Empty(t, warnings)
		return cfg.UI.Pager
	}
	assert.Equal(t, "bat --paging always", load("[ui]\npager = \"bat --paging always\"\n"))
	assert.Equal(t, "from-env", load("[ui]\ntheme = \"dark\"\n"))
	assert.Equal(t, "from-env", load("[ui]\npager = \"\"\n"), "empty means unset")
}

func TestLoad_ValidFile_OverridesDefaults(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(dir, 0o700))

	content := `
[ui]
theme = "dark"
default_method = "POST"

[http]
timeout = "60s"

[backup]
keep_last = 5
`
	require.NoError(t, os.WriteFile(
		filepath.Join(dir, "config.toml"),
		[]byte(content), 0o600,
	))

	cfg, err := config.Load(dir)
	require.NoError(t, err)
	assert.Equal(t, "dark", cfg.UI.Theme)
	assert.Equal(t, "POST", cfg.UI.DefaultMethod)
	assert.Equal(t, 60*time.Second, cfg.Timeout())
	assert.Equal(t, 5, cfg.Backup.KeepLast)
}

// Keys removed from the config schema must not stop an existing config.toml
// from loading: old [logging] and updates.auto_apply entries are ignored.
func TestLoad_RemovedKeysStillLoad(t *testing.T) {
	dir := t.TempDir()

	content := `
[logging]
level = "debug"
file = "/tmp/old.log"
max_size = "1MB"

[updates]
check = false
auto_apply = true

[ui]
theme = "dark"
`
	require.NoError(t, os.WriteFile(
		filepath.Join(dir, "config.toml"),
		[]byte(content), 0o600,
	))

	cfg, err := config.Load(dir)
	require.NoError(t, err)
	assert.Equal(t, "dark", cfg.UI.Theme)
	assert.False(t, cfg.Updates.Check)
}

func TestLastRequestID_RoundTripsWithoutReplacingConfig(t *testing.T) {
	dir := t.TempDir()
	require.NoError(
		t,
		os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[ui]\ntheme = \"dark\"\n"), 0o600),
	)

	require.NoError(t, config.SaveLastRequestID(dir, "request-123"))
	cfg, err := config.Load(dir)
	require.NoError(t, err)
	assert.Equal(t, "dark", cfg.UI.Theme)
	assert.Equal(t, "request-123", cfg.UI.LastRequestID)

	require.NoError(t, config.SaveLastRequestID(dir, ""))
	cfg, err = config.Load(dir)
	require.NoError(t, err)
	assert.Empty(t, cfg.UI.LastRequestID)
}

func TestLoad_PartialFile_FillsZerosWithDefaults(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(dir, 0o700))

	// Only override theme; everything else should be default.
	content := `
[ui]
theme = "transparent"
`
	require.NoError(t, os.WriteFile(
		filepath.Join(dir, "config.toml"),
		[]byte(content), 0o600,
	))

	cfg, err := config.Load(dir)
	require.NoError(t, err)
	assert.Equal(t, "transparent", cfg.UI.Theme)
	assert.Equal(t, 30*time.Second, cfg.Timeout(), "timeout must default when omitted")
	assert.Equal(t, 10, cfg.Backup.KeepLast, "keep_last must default when omitted")
	assert.True(t, cfg.Format.JSONOnSave, "json_on_save must default to true when omitted")
}

func TestLoad_FormatConfig_JSONOnSaveCanBeDisabled(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(dir, 0o700))

	content := `
[format]
json_on_save = false
`
	require.NoError(t, os.WriteFile(
		filepath.Join(dir, "config.toml"),
		[]byte(content), 0o600,
	))

	cfg, err := config.Load(dir)
	require.NoError(t, err)
	assert.False(t, cfg.Format.JSONOnSave)
}

func TestLoad_MigratesLegacyCurlImportBinding(t *testing.T) {
	dir := t.TempDir()
	content := "[keybindings]\nimport_curl = \"I\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.toml"), []byte(content), 0o600))
	cfg, err := config.Load(dir)
	require.NoError(t, err)
	assert.Equal(t, "i", cfg.Keybindings.ImportCurl)
	assert.Equal(t, "I", cfg.Keybindings.SidebarImportPostman)

	content = "[keybindings]\nimport_curl = \"I\"\nsidebar_import_postman = \"P\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.toml"), []byte(content), 0o600))
	cfg, err = config.Load(dir)
	require.NoError(t, err)
	assert.Equal(t, "I", cfg.Keybindings.ImportCurl)
	assert.Equal(t, "P", cfg.Keybindings.SidebarImportPostman)
}

// Issue 1: saving keybindings must never overwrite a config file it could not parse.
// config.toml can hold certificate passwords. Whichever saver creates it, the
// file must be owner-only.
func TestSavers_CreateConfigOwnerOnly(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits")
	}
	savers := map[string]func(dir string) error{
		"SaveKeybindings": func(dir string) error {
			return config.SaveKeybindings(dir, keybindings.DefaultKeybindings())
		},
		"SaveLastRequestID": func(dir string) error {
			return config.SaveLastRequestID(dir, "req-1")
		},
		"SaveTheme": func(dir string) error {
			return config.SaveTheme(dir, "dark")
		},
		"SaveClientCertificates": func(dir string) error {
			return config.SaveClientCertificates(dir, []config.ClientCertificate{
				{Host: "api.example", File: "/tmp/c.p12", Password: "secret"},
			})
		},
	}
	for name, save := range savers {
		dir := t.TempDir()
		require.NoError(t, save(dir), name)

		info, err := os.Stat(filepath.Join(dir, "config.toml"))
		require.NoError(t, err, name)
		assert.Equal(
			t,
			os.FileMode(0o600),
			info.Mode().Perm(),
			"%s must create config.toml 0600",
			name,
		)

		entries, err := os.ReadDir(dir)
		require.NoError(t, err, name)
		assert.Len(t, entries, 1, "%s must not leave temp files behind", name)
	}
}

func TestProof_SaveKeybindings_InvalidConfigIsNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	original := "[ui]\ntheme = \"dark\"\n[ui\n" // unterminated table header
	require.NoError(t, os.WriteFile(path, []byte(original), 0o600))

	err := config.SaveKeybindings(dir, keybindings.DefaultKeybindings())

	require.Error(t, err, "saving must fail when the existing config cannot be parsed")
	got, readErr := os.ReadFile(path)
	require.NoError(t, readErr)
	assert.Equal(t, original, string(got), "existing config must be left untouched")
}

// Guard test (expected to PASS): unrelated sections survive a keybindings save.
func TestProof_SaveKeybindings_PreservesOtherSections(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	original := "[http]\nmax_redirects = 3\n\n[ui]\ntheme = \"dark\"\n"
	require.NoError(t, os.WriteFile(path, []byte(original), 0o600))

	require.NoError(t, config.SaveKeybindings(dir, keybindings.DefaultKeybindings()))

	cfg, err := config.Load(dir)
	require.NoError(t, err)
	assert.Equal(t, 3, cfg.HTTP.MaxRedirects)
	assert.Equal(t, "dark", cfg.UI.Theme)
}

// A parse error must name the file, so the user knows what to fix.
func TestLoad_ParseErrorNamesTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	require.NoError(t, os.WriteFile(path, []byte("[ui\ntheme = \"dark\"\n"), 0o600))

	_, err := config.Load(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), path)
}

// writeConfig writes content as config.toml in a new directory and returns it.
func writeConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.toml"), []byte(content), 0o600))
	return dir
}

func TestValidate_RejectsValuesThatCannotWork(t *testing.T) {
	tests := []struct {
		name, content, want string
	}{
		{"negative http timeout", "[http]\ntimeout = \"-1s\"\n", "http.timeout"},
		{"negative max redirects", "[http]\nmax_redirects = -1\n", "http.max_redirects"},
		{"negative keep_last", "[backup]\nkeep_last = -1\n", "backup.keep_last"},
		{"zero check interval", "[updates]\ncheck_interval = \"0s\"\n", "updates.check_interval"},
		{"negative retry", "[updates]\nretry_after_failure = \"-1m\"\n",
			"updates.retry_after_failure"},
		{"zero updates timeout", "[updates]\ntimeout = \"0s\"\n", "updates.timeout"},
		{"empty default method", "[ui]\ndefault_method = \"\"\n", "ui.default_method"},
		{"method with space", "[ui]\ndefault_method = \"GE T\"\n", "ui.default_method"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := config.Load(writeConfig(t, tt.content))
			require.Error(t, err)
			assert.ErrorContains(t, err, tt.want)
		})
	}
}

func TestValidate_AcceptsDefaultsAndZeroValues(t *testing.T) {
	cfg := config.Default(t.TempDir())
	require.NoError(t, cfg.Validate())

	cfg.HTTP.MaxRedirects = 0
	cfg.Backup.KeepLast = 0
	require.NoError(t, cfg.Validate(), "max_redirects = 0 and keep_last = 0 are meaningful")
}

func TestLoad_ZeroHTTPTimeoutMeansNoTimeout(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.toml"),
		[]byte("[http]\ntimeout = \"0s\"\n"), 0o600))

	cfg, err := config.Load(dir)
	require.NoError(t, err)
	assert.Equal(t, time.Duration(0), cfg.Timeout())
}

func TestLoad_InvalidValueFailsAndNamesFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	require.NoError(t, os.WriteFile(path,
		[]byte("[updates]\ncheck_interval = \"0s\"\n"), 0o600))

	_, err := config.Load(dir)
	require.Error(t, err)
	assert.ErrorContains(t, err, path)
	assert.ErrorContains(t, err, "updates.check_interval")
}

func TestLoadWithWarnings_ReportsUnknownKeysAndKeepsValues(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	require.NoError(t, os.WriteFile(path, []byte(`
[ui]
theme = "dark"
themee = "light"

[http]
timout = "5s"
`), 0o600))

	cfg, warnings, err := config.LoadWithWarnings(dir)
	require.NoError(t, err)
	assert.Equal(t, "dark", cfg.UI.Theme)
	assert.Equal(t, 30*time.Second, cfg.Timeout(), "misspelled key is ignored")
	require.Len(t, warnings, 2)
	joined := strings.Join(warnings, "\n")
	assert.Contains(t, joined, `unknown setting "ui.themee"`)
	assert.Contains(t, joined, `unknown setting "http.timout"`)
	assert.Contains(t, joined, path)

	var out bytes.Buffer
	config.WriteWarnings(&out, warnings)
	assert.Equal(t, 2, strings.Count(out.String(), "quark: warning: "))
}

func TestLoadWithWarnings_MissingFileHasNoWarnings(t *testing.T) {
	_, warnings, err := config.LoadWithWarnings(t.TempDir())
	require.NoError(t, err)
	assert.Empty(t, warnings)
}

// Savers rewrite only the keys they change: the user's comments, blank lines
// and key order survive.
func TestSavers_PreserveCommentsAndOrder(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	original := `# My Quark settings

[http]
# the staging API is slow
timeout = "60s"
max_redirects = 3 # keep it short

[ui]
theme = "dark" # night mode
editor = "nano"
`
	require.NoError(t, os.WriteFile(path, []byte(original), 0o600))

	require.NoError(t, config.SaveTheme(dir, "light"))
	require.NoError(t, config.SaveLastRequestID(dir, "req-1"))
	require.NoError(t, config.SaveClientCertificates(dir, []config.ClientCertificate{
		{Host: "api.example", File: "client.p12", PasswordEnv: "CERT_PASS"},
	}))
	binds := keybindings.DefaultKeybindings()
	binds.Quit = "ctrl+q"
	require.NoError(t, config.SaveKeybindings(dir, binds))

	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	got := string(raw)
	assert.True(t, strings.HasPrefix(got, `# My Quark settings

[http]
# the staging API is slow
timeout = "60s"
max_redirects = 3 # keep it short

[ui]
theme = "light" # night mode
editor = "nano"
last_request_id = "req-1"

[[http.client_certificates]]
host = "api.example"
file = "client.p12"
password_env = "CERT_PASS"

[keybindings]
`), "unexpected config.toml:\n%s", got)
	assert.Contains(t, got, `quit = "ctrl+q"`)

	cfg, err := config.Load(dir)
	require.NoError(t, err)
	assert.Equal(t, "light", cfg.UI.Theme)
	assert.Equal(t, 3, cfg.HTTP.MaxRedirects)
	assert.Equal(t, "ctrl+q", cfg.Keybindings.Quit)
	require.Len(t, cfg.HTTP.ClientCertificates, 1)

	// Saving again with nothing changed leaves the file byte-for-byte alone.
	require.NoError(t, config.SaveKeybindings(dir, binds))
	require.NoError(t, config.SaveTheme(dir, "light"))
	again, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, got, string(again))

	// Removing the last certificate removes its table and nothing else.
	require.NoError(t, config.SaveClientCertificates(dir, nil))
	raw, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "[[http.client_certificates]]")
	assert.NotContains(t, string(raw), "\n\n\n")
	assert.Contains(t, string(raw), "max_redirects = 3 # keep it short\n")
}

// A layout the line editor cannot extend (a table made of dotted keys) still
// saves correctly, by re-encoding the whole document.
func TestSaveTheme_DottedKeyTableFallsBackToReencode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	require.NoError(t, os.WriteFile(path, []byte("ui.editor = \"nano\"\n"), 0o600))

	require.NoError(t, config.SaveTheme(dir, "light"))

	cfg, err := config.Load(dir)
	require.NoError(t, err)
	assert.Equal(t, "light", cfg.UI.Theme)
	assert.Equal(t, "nano", cfg.UI.Editor)
}

// Removing certificates can leave a parent table with no keys and no header in
// the file. That is not a difference worth re-encoding the document for.
func TestSaveClientCertificates_KeepsCommentsWithoutParentHeader(t *testing.T) {
	const kept = "# my notes\n[ui]\ntheme = \"dark\" # night\n"
	for name, original := range map[string]string{
		"last certificate removed": kept +
			"\n[[http.client_certificates]]\nhost = \"a\"\nfile = \"a.p12\"\n",
		"no certificates to remove": kept,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.toml")
			require.NoError(t, os.WriteFile(path, []byte(original), 0o600))

			require.NoError(t, config.SaveClientCertificates(dir, nil))

			raw, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, kept, strings.TrimRight(string(raw), "\n")+"\n")
		})
	}
}

// Deleting a key from a table that does not exist leaves the file alone.
func TestSaveLastRequestID_ClearWithoutUITableKeepsComments(t *testing.T) {
	const original = "# my notes\n[http]\ntimeout = \"60s\" # slow\n"
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	require.NoError(t, os.WriteFile(path, []byte(original), 0o600))

	require.NoError(t, config.SaveLastRequestID(dir, ""))

	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, original, string(raw))
}

func TestLoad_MaxDownload(t *testing.T) {
	cases := []struct {
		name  string
		value string
		want  int64
	}{
		{"integer bytes", "4096", 4096},
		{"zero is unlimited", "0", 0},
		{"plain bytes string", `"512"`, 512},
		{"bytes suffix", `"512B"`, 512},
		{"kib", `"8KiB"`, 8 << 10},
		{"kb", `"8KB"`, 8 << 10},
		{"mib", `"100MiB"`, 100 << 20},
		{"mb lower case with space", `"100 mb"`, 100 << 20},
		{"gib", `"2GiB"`, 2 << 30},
		{"gb", `"2GB"`, 2 << 30},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			content := "[http]\nmax_download = " + tc.value + "\n"
			require.NoError(
				t,
				os.WriteFile(filepath.Join(dir, "config.toml"), []byte(content), 0o600),
			)
			cfg, err := config.Load(dir)
			require.NoError(t, err)
			assert.Equal(t, tc.want, cfg.MaxDownload())
		})
	}
}

func TestLoad_MaxDownloadInvalid(t *testing.T) {
	for _, value := range []string{`"lots"`, `"-1MB"`, "-5", `"1TB"`, `""`, "true"} {
		t.Run(value, func(t *testing.T) {
			dir := t.TempDir()
			content := "[http]\nmax_download = " + value + "\n"
			require.NoError(
				t,
				os.WriteFile(filepath.Join(dir, "config.toml"), []byte(content), 0o600),
			)
			_, err := config.Load(dir)
			require.Error(t, err)
		})
	}
}

func TestSaveOpenTabs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	original := "# mine\n[ui]\ntheme = \"dark\" # favourite\n\n[custom]\nkey = 1\n"
	require.NoError(t, os.WriteFile(path, []byte(original), 0o600))

	require.NoError(t, config.SaveOpenTabs(dir, []string{"b", "a"}, "a"))
	cfg, err := config.Load(dir)
	require.NoError(t, err)
	assert.Equal(t, []string{"b", "a"}, cfg.UI.OpenTabs)
	assert.Equal(t, "a", cfg.UI.LastRequestID)
	first, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(first), "# mine\n[ui]\ntheme = \"dark\" # favourite\n")
	assert.Contains(t, string(first), "[custom]\nkey = 1\n")

	// Saving the same tabs changes nothing.
	require.NoError(t, config.SaveOpenTabs(dir, []string{"b", "a"}, "a"))
	second, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(first), string(second))

	require.NoError(t, config.SaveOpenTabs(dir, nil, ""))
	cfg, err = config.Load(dir)
	require.NoError(t, err)
	assert.Empty(t, cfg.UI.OpenTabs)
	assert.Equal(t, "a", cfg.UI.LastRequestID, "no active request keeps the last one")
}

func TestSavePaneSizesKeepsTheRestOfTheFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	original := "# mine\n[ui]\ntheme = \"dark\" # night\n\n[http]\ntimeout = \"5s\"\n"
	require.NoError(t, os.WriteFile(path, []byte(original), 0o600))

	sizes := config.PaneSizes{SidebarWidth: 34, SidebarShare: 0.25, RequestShare: 0.625}
	require.NoError(t, config.SavePaneSizes(dir, sizes))
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "# mine\n[ui]\ntheme = \"dark\" # night\nsidebar_width = 34\n"+
		"sidebar_share = 0.25\nrequest_share = 0.625\n\n[http]\ntimeout = \"5s\"\n", string(raw))

	cfg, warnings, err := config.LoadWithWarnings(dir)
	require.NoError(t, err)
	assert.Empty(t, warnings)
	assert.Equal(t, sizes, cfg.UI.PaneSizes())

	// Zero sizes remove the keys again.
	require.NoError(t, config.SavePaneSizes(dir, config.PaneSizes{}))
	raw, err = os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, original, string(raw))
}

func TestLoadRejectsImpossiblePaneSizes(t *testing.T) {
	for line, wantErr := range map[string]string{
		"sidebar_width = -1":                      "ui.sidebar_width",
		"sidebar_share = 1.0":                     "ui.sidebar_share",
		"request_share = nan":                     "ui.request_share",
		"request_share = -0.1\nsidebar_width = 0": "ui.request_share",
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.toml")
		require.NoError(t, os.WriteFile(path, []byte("[ui]\n"+line+"\n"), 0o600))
		_, err := config.Load(dir)
		require.ErrorContains(t, err, wantErr, line)
	}
}

func TestPlusKeybindingRoundTrips(t *testing.T) {
	dir := t.TempDir()
	binds := config.Default(dir).Keybindings
	assert.Equal(t, "+", binds.PaneTaller)
	binds.PaneTaller, binds.PaneShorter = "ctrl++", "+"
	require.NoError(t, config.SaveKeybindings(dir, binds))
	cfg, err := config.Load(dir)
	require.NoError(t, err)
	assert.Equal(t, "ctrl++", cfg.Keybindings.PaneTaller)
	assert.Equal(t, "+", cfg.Keybindings.PaneShorter)
}
