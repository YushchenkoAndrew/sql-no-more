package components

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// wordsTree is shop > public > tables > ..., and shop > audit > tables > ...
func wordsTree() *Tree {
	tree := &Tree{
		TreeView:            tview.NewTreeView(),
		state:               &TreeState{},
		Filter:              tview.NewInputField(),
		FoundNodeCountInput: tview.NewInputField(),
	}
	tree.Filter.SetChangedFunc(tree.search)

	root := tview.NewTreeNode("-").SetReference("-")
	tree.SetRoot(root)
	tree.SetCurrentNode(root)

	add := func(parent *tview.TreeNode, text string) *tview.TreeNode {
		node := tview.NewTreeNode(text).SetReference(text)
		parent.AddChild(node)

		return node
	}

	shop := add(root, "shop")

	for schema, names := range map[string][]string{
		"public": {"Prova_Risk_Assessment", "provider", "risk_report", "users"},
		"audit":  {"prova_log", "assessments"},
	} {
		node := add(shop, schema)
		tables := add(node, "tables")

		for _, name := range names {
			add(tables, name)
		}
	}

	return tree
}

func foundTexts(tree *Tree) []string {
	var got []string

	for _, node := range tree.state.searchFoundNodes {
		got = append(got, node.GetText())
	}

	slices.Sort(got)

	return got
}

func TestSeveralWordsAreAllLookedFor(t *testing.T) {
	cases := map[string]struct {
		query string
		want  []string
	}{
		"two words in one name":          {"prova ris", []string{"Prova_Risk_Assessment"}},
		"the other way round":            {"ris prova", []string{"Prova_Risk_Assessment"}},
		"not next to each other":         {"prova ssess", []string{"Prova_Risk_Assessment"}},
		"three words":                    {"prova risk assess", []string{"Prova_Risk_Assessment"}},
		"capitals do not matter":         {"PROVA rIs", []string{"Prova_Risk_Assessment"}},
		"repeated spaces":                {"prova     ris", []string{"Prova_Risk_Assessment"}},
		"spaces around":                  {"   prova ris   ", []string{"Prova_Risk_Assessment"}},
		"a tab between":                  {"prova\tris", []string{"Prova_Risk_Assessment"}},
		"a word twice":                   {"prova prova ris", []string{"Prova_Risk_Assessment"}},
		"one word missing":               {"prova zzz", nil},
		"a word that is nowhere":         {"zzz ris", nil},
		"the schema and the name":        {"audit prova", []string{"prova_log"}},
		"the name and the schema":        {"prova audit", []string{"prova_log"}},
		"the other schema":               {"public prova", []string{"Prova_Risk_Assessment"}},
		"database, schema and name":      {"shop public risk", []string{"Prova_Risk_Assessment", "risk_report"}},
		"one word as always":             {"risk", []string{"Prova_Risk_Assessment", "risk_report"}},
		"one word with spaces around it": {"  risk  ", []string{"Prova_Risk_Assessment", "risk_report"}},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			tree := wordsTree()

			tree.search(tc.query)

			got := foundTexts(tree)
			if !slices.Equal(got, tc.want) {
				t.Errorf("%q found %v, want %v", tc.query, got, tc.want)
			}
		})
	}
}

func TestAWordOfAnAncestorAloneDoesNotFindItsChildren(t *testing.T) {
	// "public" and "tables" are both words of ancestors of the tables: only the
	// section "tables" itself has a word of its own.
	tree := wordsTree()

	tree.search("public tables")

	for _, node := range tree.state.searchFoundNodes {
		if node.GetText() != "tables" {
			t.Errorf("%q was found by the words of its ancestors", node.GetText())
		}
	}

	if len(tree.state.searchFoundNodes) == 0 {
		t.Error("the section was not found")
	}
}

func TestTheBestMatchOfSeveralWordsIsFirstAndIsSelected(t *testing.T) {
	tree := wordsTree()

	tree.search("risk report")

	if len(tree.state.searchFoundNodes) == 0 || tree.state.searchFoundNodes[0].GetText() != "risk_report" {
		t.Fatalf("found %v", foundTexts(tree))
	}

	if tree.GetCurrentNode() != tree.state.searchFoundNodes[0] {
		t.Error("the best match is not the selected node")
	}
}

func TestAnEmptyQueryBringsBackTheWholeTree(t *testing.T) {
	for _, empty := range []string{"", "   ", "\t "} {
		tree := wordsTree()
		root := tree.GetRoot()

		tree.search("prova ris")
		if tree.state.hiddenNodes == nil {
			// The option that filters the tree is off: do what it does.
			tree.state.hiddenNodes = hideUnmatched(root, tree.state.searchFoundNodes)
		}

		if len(visibleTreeNodes(root)) >= 12 {
			t.Fatalf("the filter hid nothing")
		}

		tree.search(empty)

		if len(tree.state.searchFoundNodes) != 0 || tree.state.currentFocusFoundNode != nil {
			t.Errorf("%q: there are still found nodes", empty)
		}

		if tree.state.hiddenNodes != nil {
			t.Errorf("%q: nodes are still hidden", empty)
		}

		if got := len(root.GetChildren()[0].GetChildren()); got != 2 {
			t.Errorf("%q: %d schemas, want 2", empty, got)
		}
	}
}

func TestADottedPathKeepsItsMeaning(t *testing.T) {
	tree := wordsTree()

	tree.search("shop.audit.prova")

	if got := foundTexts(tree); !slices.Equal(got, []string{"prova_log"}) {
		t.Errorf("found %v", got)
	}
}

func TestSearchTermsSplitOnAnyWhiteSpaceAndDropRepeats(t *testing.T) {
	got := searchTerms("  a\t b\n\nc   a ")
	if !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("%q", got)
	}

	if len(searchTerms("   ")) != 0 {
		t.Error("only spaces are no terms")
	}
}

// bigWordsTree has 50,000 tables in 50 schemas.
func bigWordsTree() *Tree {
	tree := wordsTree()
	root := tree.GetRoot()
	root.ClearChildren()

	for s := 0; s < 50; s++ {
		schema := tview.NewTreeNode(fmt.Sprintf("schema_%02d", s)).SetReference("s")
		root.AddChild(schema)

		for n := 0; n < 1000; n++ {
			schema.AddChild(tview.NewTreeNode(fmt.Sprintf("table_%04d_risk_%d", n, s)).SetReference("t"))
		}
	}

	return tree
}

func BenchmarkSearchOneWord50kNodes(b *testing.B) {
	tree := bigWordsTree()

	b.ResetTimer()

	for range b.N {
		tree.search("risk")
	}
}

func BenchmarkSearchThreeWords50kNodes(b *testing.B) {
	tree := bigWordsTree()

	b.ResetTimer()

	for range b.N {
		tree.search("schema_07 table risk")
	}
}

func TestSeveralWordsAreNotMuchSlowerThanOneOnABigSchema(t *testing.T) {
	if testing.Short() {
		t.Skip("timing")
	}

	one := testing.Benchmark(BenchmarkSearchOneWord50kNodes)
	three := testing.Benchmark(BenchmarkSearchThreeWords50kNodes)

	// Every word is one more comparison per node: a few times the work of one
	// word at most. A search that walked the ancestors of every node for every
	// word would be a hundred times slower.
	if three.NsPerOp() > one.NsPerOp()*8 {
		t.Errorf("three words take %d ns, one word %d ns", three.NsPerOp(), one.NsPerOp())
	}

	t.Logf("one word %v, three words %v (50,000 nodes)", strings.TrimSpace(one.String()), strings.TrimSpace(three.String()))
}

// ── a new search starts empty ───────────────────────────────────────────────

func TestANewSearchStartsEmptyAndKeepsTheCursor(t *testing.T) {
	tree := wordsTree()
	root := tree.GetRoot()

	tree.Filter.SetText("prova ris")

	best := tree.state.searchFoundNodes[0]
	if tree.GetCurrentNode() != best {
		t.Fatal("the search did not select its best match")
	}

	tree.FoundNodeCountInput.SetText("[1/1]")
	tree.setPaddingTop(1)

	expanded := map[*tview.TreeNode]bool{}
	root.Walk(func(node, _ *tview.TreeNode) bool {
		expanded[node] = node.IsExpanded()
		return true
	})

	tree.beginSearch()

	if tree.Filter.GetText() != "" {
		t.Errorf("the words of the last search stayed: %q", tree.Filter.GetText())
	}

	if tree.FoundNodeCountInput.GetText() != "" || tree.paddingTop != 0 {
		t.Error("the count of the last search stayed")
	}

	if len(tree.state.searchFoundNodes) != 0 || tree.state.currentFocusFoundNode != nil {
		t.Error("the nodes of the last search stayed")
	}

	// Nothing else moved: the cursor is where it was and what was open is open.
	if tree.GetCurrentNode() != best {
		t.Error("the cursor moved")
	}

	root.Walk(func(node, _ *tview.TreeNode) bool {
		// Nodes the last search hid come back; the ones that were there stay as they were.
		if was, there := expanded[node]; there && node.IsExpanded() != was {
			t.Errorf("node %q was opened or closed", node.GetText())
		}

		return true
	})

	// Typing goes on searching as before.
	tree.Filter.SetText("audit prova")

	if got := foundTexts(tree); !slices.Equal(got, []string{"prova_log"}) {
		t.Errorf("the new search found %v", got)
	}
}

func TestANewSearchShowsAgainWhatTheLastOneHid(t *testing.T) {
	tree := wordsTree()
	root := tree.GetRoot()

	tree.Filter.SetText("prova ris")

	if tree.state.hiddenNodes == nil {
		tree.state.hiddenNodes = hideUnmatched(root, tree.state.searchFoundNodes)
	}

	if len(root.GetChildren()[0].GetChildren()) != 1 {
		t.Fatal("the search hid nothing")
	}

	tree.beginSearch()

	if got := len(root.GetChildren()[0].GetChildren()); got != 2 {
		t.Errorf("%d schemas are shown, want 2", got)
	}
}

func TestTheSearchKeyStartsEmptyThroughTheKeymap(t *testing.T) {
	tree := NewTree("shop", newRefreshCallDriver(), nil)

	tree.Filter.SetText("old words")
	tree.FoundNodeCountInput.SetText("[1/3]")

	handler := tree.GetInputCapture()
	if handler == nil {
		t.Fatal("the tree has no input handler")
	}

	handler(tcell.NewEventKey(tcell.KeyRune, '/', tcell.ModNone))

	if got := tree.Filter.GetText(); got != "" {
		t.Errorf("the search started with %q", got)
	}

	if tree.FoundNodeCountInput.GetText() != "" {
		t.Error("the count of the last search stayed")
	}

	if !tree.GetIsFiltering() {
		t.Error("the search did not start")
	}
}

func TestEscapeInTheSearchStillCancelsIt(t *testing.T) {
	tree := wordsTree()
	tree.Filter.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEscape {
			tree.ClearSearch()
		}
	})

	tree.Filter.SetText("prova ris")

	tree.ClearSearch()

	if tree.Filter.GetText() != "" || len(tree.state.searchFoundNodes) != 0 {
		t.Error("Escape did not cancel the search")
	}
}
