package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Dan6erbond/greenlight/internal/domain"
)

// testEnv points every lookup at folders under a fresh temporary directory.
type testEnv struct {
	home, xdg, appData string
}

func newTestEnv(t *testing.T, withXDG bool) (Env, testEnv) {
	t.Helper()
	root := t.TempDir()
	te := testEnv{
		home:    filepath.Join(root, "home"),
		appData: filepath.Join(root, "appdata"),
	}
	if withXDG {
		te.xdg = filepath.Join(root, "xdg")
	}
	env := Env{
		HomeDir:       func() (string, error) { return te.home, nil },
		UserConfigDir: func() (string, error) { return te.appData, nil },
		Getenv: func(k string) string {
			if k == "XDG_CONFIG_HOME" {
				return te.xdg
			}
			return ""
		},
	}
	return env, te
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSearchDirsOrder(t *testing.T) {
	env, te := newTestEnv(t, true)
	got := env.SearchDirs()
	want := []string{
		filepath.Join(te.home, ".greenlight"),
		filepath.Join(te.xdg, "greenlight"),
		filepath.Join(te.appData, "greenlight"),
	}
	if !slices.Equal(got, want) {
		t.Fatalf("SearchDirs() = %v, want %v", got, want)
	}
}

func TestSearchDirsSkipsUnsetXDG(t *testing.T) {
	env, te := newTestEnv(t, false)
	got := env.SearchDirs()
	want := []string{filepath.Join(te.home, ".greenlight"), filepath.Join(te.appData, "greenlight")}
	if !slices.Equal(got, want) {
		t.Fatalf("SearchDirs() = %v, want %v", got, want)
	}
}

func TestSearchDirsIgnoresRelativeXDG(t *testing.T) {
	env, te := newTestEnv(t, false)
	env.Getenv = func(k string) string {
		if k == "XDG_CONFIG_HOME" {
			return filepath.Join("relative", "xdg")
		}
		return ""
	}
	got := env.SearchDirs()
	want := []string{filepath.Join(te.home, ".greenlight"), filepath.Join(te.appData, "greenlight")}
	if !slices.Equal(got, want) {
		t.Fatalf("SearchDirs() = %v, want %v (a relative XDG_CONFIG_HOME must be ignored)", got, want)
	}
}

func TestWriteGoesThroughASymlink(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "dotfiles", FileName)
	writeFile(t, target, "settings: {}\n")
	link := filepath.Join(root, "home", ".greenlight", FileName)
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("creating symlinks is not allowed here: %v", err)
	}
	if err := Write(link, Defaults()); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("the symlink was replaced by a file (%v)", err)
	}
	raw, err := os.ReadFile(target)
	if err != nil || !strings.Contains(string(raw), "ignoreGlobs:") {
		t.Fatalf("the target was not written: %v\n%s", err, raw)
	}
}

func TestSearchDirsDropsDuplicatesAndFailures(t *testing.T) {
	env, te := newTestEnv(t, true)
	te.appData = te.xdg // as on Linux, where UserConfigDir is XDG_CONFIG_HOME
	env.UserConfigDir = func() (string, error) { return te.appData, nil }
	env.HomeDir = func() (string, error) { return "", errors.New("no home") }
	got := env.SearchDirs()
	want := []string{filepath.Join(te.xdg, "greenlight")}
	if !slices.Equal(got, want) {
		t.Fatalf("SearchDirs() = %v, want %v", got, want)
	}
}

func TestFindFirstExistingWins(t *testing.T) {
	env, te := newTestEnv(t, true)
	xdgFile := filepath.Join(te.xdg, "greenlight", FileName)
	appFile := filepath.Join(te.appData, "greenlight", FileName)
	writeFile(t, appFile, "settings:\n  readingPaceLinesPerHour: 100\n")
	writeFile(t, xdgFile, "settings:\n  readingPaceLinesPerHour: 200\n")

	path, found, err := env.Find()
	if err != nil || !found || path != xdgFile {
		t.Fatalf("Find() = %q, %v, %v; want the XDG file", path, found, err)
	}

	homeFile := filepath.Join(te.home, ".greenlight", FileName)
	writeFile(t, homeFile, "settings:\n  readingPaceLinesPerHour: 300\n")
	if path, _, _ = env.Find(); path != homeFile {
		t.Fatalf("Find() = %q; want the home file %q", path, homeFile)
	}
}

func TestFindIgnoresFolderNamedLikeTheFile(t *testing.T) {
	env, te := newTestEnv(t, false)
	if err := os.MkdirAll(filepath.Join(te.home, ".greenlight", FileName), 0o700); err != nil {
		t.Fatal(err)
	}
	appFile := filepath.Join(te.appData, "greenlight", FileName)
	writeFile(t, appFile, "{}\n")
	if path, found, err := env.Find(); err != nil || !found || path != appFile {
		t.Fatalf("Find() = %q, %v, %v; want %q", path, found, err, appFile)
	}
}

func TestOpenSeedsDefaultsOnFirstRun(t *testing.T) {
	env, te := newTestEnv(t, true)
	s, err := Open(env)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(te.home, ".greenlight", FileName)
	if s.Path() != want || !s.Created() {
		t.Fatalf("Open() path %q created %v; want %q created", s.Path(), s.Created(), want)
	}
	raw, err := os.ReadFile(want)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, key := range []string{"readingPaceLinesPerHour: 300", "refreshIntervalMinutes: 5", "path: cache.db", "- pnpm-lock.yaml", "- '*.min.js'"} {
		if !strings.Contains(text, key) {
			t.Errorf("seeded file lacks %q:\n%s", key, text)
		}
	}

	// Reading it back yields the defaults.
	again, err := Open(env)
	if err != nil {
		t.Fatal(err)
	}
	if again.Created() {
		t.Error("second Open() created the file again")
	}
	got := again.Settings()
	if !slices.Equal(got.IgnoreGlobs, DefaultIgnoreGlobs) || got.ReadingPaceLinesPerHour != 300 || got.RefreshIntervalMinutes != 5 {
		t.Fatalf("read-back settings = %+v", got)
	}
}

func TestSaveRoundTripKeepsCamelCaseAndRepoKeys(t *testing.T) {
	env, _ := newTestEnv(t, false)
	s, err := Open(env)
	if err != nil {
		t.Fatal(err)
	}
	ref := domain.RepoRef{Provider: domain.ProviderGitHub, Host: "github.com", Account: "octocat", FullPath: "Octo/Hello-World"}
	cfg := s.Config()
	cfg.Dashboards = append(cfg.Dashboards, Dashboard{
		ID: "work", Name: "Work", Mode: domain.ModeMyPRs, Repos: []domain.RepoRef{ref},
		DefaultFilter: domain.FilterNotMine, ShowDrafts: true, ExcludedAuthors: []string{"dependabot[bot]"},
	})
	cfg.Repos[ref.Key()] = RepoSettings{IgnoreGlobs: []string{"docs/**"}}
	cfg.Settings.IgnoreGlobs = []string{"only.this"}
	cfg.Settings.RefreshIntervalMinutes = 1 // below the minimum, clamped to 2
	if _, err := s.Save(cfg); err != nil {
		t.Fatal(err)
	}

	raw, _ := os.ReadFile(s.Path())
	for _, key := range []string{"defaultFilter: not_mine", "showDrafts: true", "fullPath: Octo/Hello-World", "github:github.com/octo/hello-world:", "ignoreGlobs:"} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("saved file lacks %q:\n%s", key, raw)
		}
	}

	got, err := Load(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Dashboards) != 1 || got.Dashboards[0].Repos[0] != ref || got.Dashboards[0].Mode != domain.ModeMyPRs {
		t.Fatalf("dashboards read back as %+v", got.Dashboards)
	}
	if rs, ok := got.Repos[ref.Key()]; !ok || !slices.Equal(rs.IgnoreGlobs, []string{"docs/**"}) {
		t.Fatalf("repos read back as %+v", got.Repos)
	}
	// A shorter list than the defaults must not keep trailing default entries.
	if !slices.Equal(got.Settings.IgnoreGlobs, []string{"only.this"}) {
		t.Fatalf("ignore globs read back as %v", got.Settings.IgnoreGlobs)
	}
	if got.Settings.RefreshIntervalMinutes != MinRefreshIntervalMinutes {
		t.Fatalf("refresh interval = %d, want the minimum", got.Settings.RefreshIntervalMinutes)
	}
}

func TestLoadKeepsAnExplicitlyEmptyIgnoreList(t *testing.T) {
	env, te := newTestEnv(t, false)
	writeFile(t, filepath.Join(te.home, ".greenlight", FileName), "settings:\n  ignoreGlobs: []\n")
	s, err := Open(env)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Settings(); len(got.IgnoreGlobs) != 0 || got.RefreshIntervalMinutes != 5 || got.ReadingPaceLinesPerHour != 300 {
		t.Fatalf("settings = %+v; want an empty list and default numbers", got)
	}
}

func TestSaveRejectsInvalidDashboards(t *testing.T) {
	env, _ := newTestEnv(t, false)
	s, err := Open(env)
	if err != nil {
		t.Fatal(err)
	}
	cfg := s.Config()
	cfg.Dashboards = []Dashboard{{ID: "a", Name: "A", Mode: "nonsense"}, {ID: "a", Name: "B"}}
	if _, err := s.Save(cfg); err == nil {
		t.Fatal("Save() accepted an unknown mode and a duplicate id")
	}
}

func TestMergeDefaultIgnoreGlobs(t *testing.T) {
	user := []string{"custom/**", "yarn.lock"}
	merged, added := MergeDefaultIgnoreGlobs(user)
	if added != len(DefaultIgnoreGlobs)-1 {
		t.Fatalf("added = %d, want %d", added, len(DefaultIgnoreGlobs)-1)
	}
	if merged[0] != "custom/**" || merged[1] != "yarn.lock" {
		t.Fatalf("user globs not kept first: %v", merged[:2])
	}
	for _, g := range DefaultIgnoreGlobs {
		if !slices.Contains(merged, g) {
			t.Errorf("merged list lacks %q", g)
		}
	}
	if _, again := MergeDefaultIgnoreGlobs(merged); again != 0 {
		t.Fatalf("second merge added %d", again)
	}
	if !slices.Equal(user, []string{"custom/**", "yarn.lock"}) {
		t.Fatal("MergeDefaultIgnoreGlobs modified its input")
	}
}

func TestStoreRestoreDefaultIgnoreGlobs(t *testing.T) {
	env, _ := newTestEnv(t, false)
	s, err := Open(env)
	if err != nil {
		t.Fatal(err)
	}
	cfg := s.Config()
	cfg.Settings.IgnoreGlobs = []string{"mine.txt", "go.sum"}
	if _, err := s.Save(cfg); err != nil {
		t.Fatal(err)
	}
	saved, added, err := s.RestoreDefaultIgnoreGlobs()
	if err != nil {
		t.Fatal(err)
	}
	if added != len(DefaultIgnoreGlobs)-1 || saved.Settings.IgnoreGlobs[0] != "mine.txt" {
		t.Fatalf("added %d, globs %v", added, saved.Settings.IgnoreGlobs)
	}
	got, err := Load(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Settings.IgnoreGlobs, saved.Settings.IgnoreGlobs) {
		t.Fatal("restored globs were not written to the file")
	}
}

func TestResolveCachePath(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	homeFn := func() (string, error) { return home, nil }
	configPath := filepath.Join(root, "cfg", "greenlight", FileName)
	abs := filepath.Join(root, "elsewhere", "c.db")

	cases := []struct{ in, want string }{
		{"", filepath.Join(root, "cfg", "greenlight", "cache.db")},
		{"cache.db", filepath.Join(root, "cfg", "greenlight", "cache.db")},
		{"data/cache.db", filepath.Join(root, "cfg", "greenlight", "data", "cache.db")},
		{"~/gl/cache.db", filepath.Join(home, "gl", "cache.db")},
		{`~\gl\cache.db`, filepath.Join(home, "gl", "cache.db")},
		{"~", home},
		{abs, abs},
	}
	for _, c := range cases {
		got, err := ResolveCachePath(configPath, c.in, homeFn)
		if err != nil {
			t.Fatalf("ResolveCachePath(%q): %v", c.in, err)
		}
		if got != c.want {
			t.Errorf("ResolveCachePath(%q) = %q, want %q", c.in, got, c.want)
		}
	}

	if _, err := ResolveCachePath(configPath, "~/x", func() (string, error) { return "", errors.New("no home") }); err == nil {
		t.Error("ResolveCachePath with a failing home lookup returned no error")
	}
}

func TestStoreCachePathUsesConfigFolder(t *testing.T) {
	env, te := newTestEnv(t, false)
	appFile := filepath.Join(te.appData, "greenlight", FileName)
	writeFile(t, appFile, "cache:\n  path: sub/c.db\n")
	s, err := Open(env)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.CachePath()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(te.appData, "greenlight", "sub", "c.db"); got != want {
		t.Fatalf("CachePath() = %q, want %q", got, want)
	}
}
