//go:build linux && vivagtk

package linux

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/text"
)

func TestGTKPreeditClause(t *testing.T) {
	g, err := loadGTK()
	if err != nil {
		if strings.Contains(err.Error(), "cannot open") {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	// A real attribute list exercises the Pango ABI without a display or IM daemon.
	api := &gtkLibrary{libraries: g.libraries}
	var newList func() uintptr
	var insert func(uintptr, uintptr)
	var background func(uint16, uint16, uint16) uintptr
	var version func() int32
	api.bind(&version, "pango_version")
	api.bind(&newList, "pango_attr_list_new")
	api.bind(&insert, "pango_attr_list_insert")
	api.bind(&background, "pango_attr_background_new")
	if api.err != nil {
		t.Fatal(api.err)
	}
	t.Logf("Pango %d", version())
	ime := gtkIME{g: g}
	list := newList()
	defer g.attrListUnref(list)
	const value = "前中文a"
	if _, ok := ime.clause(list, value); ok {
		t.Fatal("empty list selected a clause")
	}
	attr := background(0, 0, 0)
	a := (*pangoAttribute)(unsafePointer(attr))
	a.start, a.end = 3, 9
	insert(list, attr)
	for range 2 {
		if got, ok := ime.clause(list, value); !ok || got != (text.Range{Start: 1, End: 3}) {
			t.Fatalf("clause = %v, %v", got, ok)
		}
	}

	tail := newList()
	defer g.attrListUnref(tail)
	attr = background(0, 0, 0)
	a = (*pangoAttribute)(unsafePointer(attr))
	a.start, a.end = 6, ^uint32(0)
	insert(tail, attr)
	if got, ok := ime.clause(tail, value); !ok || got != (text.Range{Start: 2, End: 4}) {
		t.Fatalf("open-ended clause = %v, %v", got, ok)
	}
}
