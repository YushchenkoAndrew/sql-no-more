package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jorgerojas26/lazysql/internal/projectcfg"
)

// inDir runs the test with the working directory changed.
func inDir(t *testing.T, dir string) {
	t.Helper()

	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = os.Chdir(old) })
}

func write(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func realPath(t *testing.T, path string) string {
	t.Helper()

	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}

	return resolved
}

func TestProjectFileIsFoundInTheCurrentDirectoryAndInItsParents(t *testing.T) {
	root := realPath(t, t.TempDir())
	deep := filepath.Join(root, "a", "b", "c")

	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}

	write(t, filepath.Join(root, ".sql-no-more.toml"), "[ui]\n")

	inDir(t, deep)

	got, err := FindLocalConfig()
	if err != nil || realPath(t, got) != filepath.Join(root, ".sql-no-more.toml") {
		t.Fatalf("from a child: %q, %v", got, err)
	}

	inDir(t, root)

	if got, err = FindLocalConfig(); err != nil || realPath(t, got) != filepath.Join(root, ".sql-no-more.toml") {
		t.Fatalf("from the directory: %q, %v", got, err)
	}
}

func TestTheNearestProjectFileWinsAndTheNewNameComesFirstInADirectory(t *testing.T) {
	root := realPath(t, t.TempDir())
	child := filepath.Join(root, "child")

	write(t, filepath.Join(root, ".sql-no-more.toml"), "")
	write(t, filepath.Join(child, ".lazysql.toml"), "")

	inDir(t, child)

	if got, _ := FindLocalConfig(); realPath(t, got) != filepath.Join(child, ".lazysql.toml") {
		t.Errorf("the nearest did not win: %q", got)
	}

	write(t, filepath.Join(child, ".sql-no-more.toml"), "")

	if got, _ := FindLocalConfig(); realPath(t, got) != filepath.Join(child, ".sql-no-more.toml") {
		t.Errorf("the new name did not come first: %q", got)
	}
}

func TestTheSearchStopsAtTheRootOfTheRepository(t *testing.T) {
	root := realPath(t, t.TempDir())
	repo := filepath.Join(root, "repo")
	inside := filepath.Join(repo, "src")

	write(t, filepath.Join(root, ".sql-no-more.toml"), "")

	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}

	inDir(t, inside)

	if got, err := FindLocalConfig(); err != nil || got != "" {
		t.Errorf("found %q above the repository (%v)", got, err)
	}
}

func TestADirectoryNamedLikeAProjectFileIsNotOne(t *testing.T) {
	root := realPath(t, t.TempDir())

	if err := os.MkdirAll(filepath.Join(root, ".sql-no-more.toml"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	inDir(t, root)

	if got, _ := FindLocalConfig(); got != "" {
		t.Errorf("found a directory: %q", got)
	}
}

func TestANamedConfigFileThatIsMissingIsAnErrorWithNoFallback(t *testing.T) {
	root := realPath(t, t.TempDir())

	// A project file is right there, and still it is not used instead.
	write(t, filepath.Join(root, ".sql-no-more.toml"), "[ui]\ntheme = \"nord\"\n")
	inDir(t, root)

	missing := filepath.Join(root, "nowhere", "config.toml")

	err := LoadConfigWith(LoadOptions{File: missing, Explicit: true})
	if err == nil || !strings.Contains(err.Error(), "does not exist") || !strings.Contains(err.Error(), missing) {
		t.Fatalf("error = %v", err)
	}

	// The file of the user that is missing is not an error: it is the first run.
	if err := os.Remove(filepath.Join(root, ".sql-no-more.toml")); err != nil {
		t.Fatal(err)
	}

	if err := LoadConfigWith(LoadOptions{File: missing, NoLocal: true}); err != nil && strings.Contains(err.Error(), "does not exist") {
		t.Errorf("a missing default file is an error: %v", err)
	}
}

func TestAPasswordInTheFileIsWarnedAboutUnlessItComesFromTheEnvironment(t *testing.T) {
	dir := t.TempDir()
	literal := filepath.Join(dir, "literal.toml")
	fromEnv := filepath.Join(dir, "env.toml")

	write(t, literal, "[connection]\ndriver = \"postgres\"\npassword = \"hunter2\"\n")
	write(t, fromEnv, "[connection]\ndriver = \"postgres\"\npassword = \"${env:DB_PASSWORD}\" # kept out of the file\n")

	withPassword := &projectcfg.Project{Connection: &projectcfg.Connection{Password: "hunter2"}}

	warning := (&Config{Project: withPassword, ProjectFile: literal}).ProjectPasswordWarning()
	if !strings.Contains(warning, "Do not commit") || !strings.Contains(warning, literal) {
		t.Errorf("warning = %q", warning)
	}

	if strings.Contains(warning, "hunter2") {
		t.Errorf("the warning has the password: %q", warning)
	}

	if got := (&Config{Project: withPassword, ProjectFile: fromEnv}).ProjectPasswordWarning(); got != "" {
		t.Errorf("a password from the environment was warned about: %q", got)
	}

	if got := (&Config{Project: &projectcfg.Project{Connection: &projectcfg.Connection{}}, ProjectFile: literal}).ProjectPasswordWarning(); got != "" {
		t.Errorf("no password, a warning: %q", got)
	}

	if got := (&Config{}).ProjectPasswordWarning(); got != "" {
		t.Errorf("no project, a warning: %q", got)
	}
}

func TestTheWarningSaysWhenOtherUsersCanReadTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "open.toml")
	write(t, path, "[connection]\npassword = \"x\"\n")

	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	project := &projectcfg.Project{Connection: &projectcfg.Connection{Password: "x"}}

	if got := (&Config{Project: project, ProjectFile: path}).ProjectPasswordWarning(); !strings.Contains(got, "chmod 600") {
		t.Errorf("warning = %q", got)
	}

	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}

	if got := (&Config{Project: project, ProjectFile: path}).ProjectPasswordWarning(); strings.Contains(got, "chmod") {
		t.Errorf("a private file was told to be chmoded: %q", got)
	}
}

func TestRawConnectionPasswordLooksOnlyInTheConnectionTable(t *testing.T) {
	cases := []struct {
		text  string
		want  string
		found bool
	}{
		{"[connection]\npassword = \"a\"\n", `"a"`, true},
		{"[other]\npassword = \"a\"\n[connection]\nhost = \"h\"\n", "", false},
		{"[connection]\nhost = \"h\"\n[connection.options]\npassword = \"opt\"\n", "", false},
		{"[connection] # the one\n  password   =   \"${env:X}\"  \n", `"${env:X}"`, true},
		{"password = \"top\"\n[connection]\nhost = 1\n", "", false},
		{"", "", false},
	}

	for _, tc := range cases {
		got, found := rawConnectionPassword([]byte(tc.text))
		if got != tc.want || found != tc.found {
			t.Errorf("%q: got %q, %v; want %q, %v", tc.text, got, found, tc.want, tc.found)
		}
	}
}

func TestUseThemePresetRejectsAnUnknownThemeAndKeepsTheOne(t *testing.T) {
	oldStyles, oldConfig := Styles, App.config

	t.Cleanup(func() { Styles, App.config = oldStyles, oldConfig })

	App.config = defaultConfig()

	if err := UseThemePreset("nord"); err != nil {
		t.Fatalf("nord: %v", err)
	}

	nord := Styles

	err := UseThemePreset("no-such-theme")
	if err == nil || !strings.Contains(err.Error(), "no-such-theme") || !strings.Contains(err.Error(), "nord") {
		t.Fatalf("error = %v (it should name the theme and list the ones there are)", err)
	}

	if Styles != nord {
		t.Error("a theme that does not exist changed the active one")
	}

	// It is for this run: nothing is kept in the config.
	if App.config.Theme != nil {
		t.Errorf("--theme was written to the config: %+v", App.config.Theme)
	}
}

func TestUseThemePresetKeepsTheTransparencyOfTheConfig(t *testing.T) {
	oldStyles, oldConfig, oldTransparent := Styles, App.config, TransparentTheme

	t.Cleanup(func() { Styles, App.config, TransparentTheme = oldStyles, oldConfig, oldTransparent })

	App.config = defaultConfig()
	App.config.Theme = &ThemeConfig{Preset: "dracula", Transparent: true}

	if err := UseThemePreset("nord"); err != nil {
		t.Fatal(err)
	}

	if !TransparentTheme {
		t.Error("the transparency of the config was lost")
	}

	if App.config.Theme.Preset != "dracula" {
		t.Errorf("the config now says %q", App.config.Theme.Preset)
	}
}

func TestEveryPresetCanBeBuilt(t *testing.T) {
	for _, name := range ThemePresetNames() {
		if _, err := NewTheme(ThemeConfig{Preset: name}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
