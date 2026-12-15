// Package doccheck holds a test that the links of the Markdown files of the
// repository point at something: a file that exists and, for a #fragment, a
// heading that exists. A heading that is renamed breaks the links to it
// without a sound otherwise.
package doccheck

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	headingPattern = regexp.MustCompile(`(?m)^#{1,6}[ \t]+(.+?)[ \t]*$`)
	linkPattern    = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	fencePattern   = regexp.MustCompile("(?s)```.*?```")
	slugDrop       = regexp.MustCompile(`[^\p{L}\p{N}_\- ]`)
)

// slug is the anchor that GitHub makes of a heading.
func slug(heading string) string {
	heading = strings.ToLower(strings.TrimSpace(heading))
	heading = slugDrop.ReplaceAllString(heading, "")

	return strings.ReplaceAll(heading, " ", "-")
}

func repositoryRoot(t *testing.T) string {
	t.Helper()

	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			t.Skip("no go.mod above the test: not in the repository")
		}

		dir = parent
	}
}

func TestMarkdownLinksPointAtSomething(t *testing.T) {
	root := repositoryRoot(t)

	var files []string

	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if entry.IsDir() {
			switch entry.Name() {
			case ".git", ".beans", "node_modules", "vendor", "testdata":
				return filepath.SkipDir
			}

			return nil
		}

		if strings.HasSuffix(path, ".md") {
			files = append(files, path)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	read := func(path string) string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		return fencePattern.ReplaceAllString(string(data), "")
	}

	anchors := map[string]map[string]bool{}

	for _, file := range files {
		set := map[string]bool{}
		for _, match := range headingPattern.FindAllStringSubmatch(read(file), -1) {
			set[slug(match[1])] = true
		}

		anchors[file] = set
	}

	for _, file := range files {
		for _, match := range linkPattern.FindAllStringSubmatch(read(file), -1) {
			link := match[1]
			if strings.Contains(link, "://") || strings.HasPrefix(link, "mailto:") {
				continue
			}

			path, fragment, _ := strings.Cut(link, "#")

			target := file
			if path != "" {
				target = filepath.Join(filepath.Dir(file), path)
			}

			rel, _ := filepath.Rel(root, file)

			if _, err := os.Stat(target); err != nil {
				t.Errorf("%s: the link %q points at a file that does not exist", rel, link)
				continue
			}

			if fragment != "" && strings.HasSuffix(target, ".md") && !anchors[target][fragment] {
				t.Errorf("%s: the link %q points at a heading that does not exist", rel, link)
			}
		}
	}
}
