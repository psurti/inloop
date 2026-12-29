package view

import (
	"os"
	"testing"

	"github.com/psurti/inloop/internal/colour"
	"github.com/psurti/inloop/internal/doc"
	"github.com/psurti/inloop/internal/page"
	"github.com/psurti/inloop/internal/testrepo"
)

// half is a changed file that waits for two pages, and has only the new one.
func half() *file {
	f := newFile(&doc.File{Path: "a.md", OldPath: "a.md", Status: 'M'})
	f.md.paged = false
	f.text, f.loaded = doc.Plain("# A\n"), true
	f.md.next = &target{two: true}
	f.md.parsed.docs[1] = &version{Doc: &page.Doc{}}
	return f
}

// Asking for one page instead of two shows it at once if it is there.
func TestOnePageInsteadOfTwo(t *testing.T) {
	f := half()
	a := &App{doc: &document{files: []*file{f}}, W: 120, H: 30}
	a.relayout(place{}, 0)
	f.md.parsed.colours[a.engine][1] = &[][]uint32{}
	f.colours[a.engine] = &[2]colour.Spans{}
	a.togglePages(0)
	if !f.md.paged || f.md.two || f.md.next != nil {
		t.Errorf("%+v", f.md)
	}
}

// A refresh can leave a file with one version, so that nothing is missing.
func TestRefreshEndsTheWait(t *testing.T) {
	f, n := half(), half()
	n.Status, n.md.next = 'A', nil
	(&App{}).keepPage(f, n)
	if !n.md.paged || n.md.next != nil {
		t.Errorf("%+v", n.md)
	}
}

// A file that cannot be read ends the wait with the reason, and its page comes
// after a refresh.
func TestPageOfAFileThatCannotBeRead(t *testing.T) {
	g := testrepo.New(t)
	g.Write("a.md", "# One\n")
	g.Commit("one")
	g.Write("a.md", "# Two\n")
	d := start(t, g.Dir, 120, 30)
	f := newFile(d.doc.files[0].File)
	f.md.paged = false
	d.doc.files[0] = f
	d.lay = nil
	d.relayout(place{}, 0)
	os.Chmod(g.Dir+"/a.md", 0)
	d.Key("v")
	if d.msg != preparing {
		t.Fatal(d.msg)
	}
	d.settle()
	d.has("Could not load: ", "Permission denied")
	if d.msg == preparing {
		t.Error("it still says that it prepares the page")
	}
	os.Chmod(g.Dir+"/a.md", 0o644)
	d.press("r")
	if !d.doc.files[0].md.paged {
		t.Error("no page after the refresh")
	}
}
