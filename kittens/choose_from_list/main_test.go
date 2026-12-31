// License: GPLv3 Copyright: 2026, Kovid Goyal, <kovid at kovidgoyal.net>

package choose_from_list

import (
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/kovidgoyal/kitty/tools/tui/loop"
	"github.com/kovidgoyal/kitty/tools/wcswidth"
)

var _ = fmt.Print

func new_test_handler(t *testing.T, selected string, titles ...string) *handler {
	t.Helper()
	input := &InputData{Title: "test", Selected: selected}
	for i, title := range titles {
		input.Entries = append(input.Entries, Entry{Id: fmt.Sprint(i + 1), Title: title})
	}
	lp, err := loop.New()
	if err != nil {
		t.Fatal(err)
	}
	h, err := new_handler(lp, input, NewConfig())
	if err != nil {
		t.Fatal(err)
	}
	h.screen_size = loop.ScreenSize{WidthCells: 40, HeightCells: 6}
	return h
}

func (h *handler) shown_ids() (ans []string) {
	for _, m := range h.matches {
		ans = append(ans, m.entry.Id)
	}
	return
}

func TestChooseFromListInput(t *testing.T) {
	for _, raw := range []string{"", "{", `{"entries": 1}`} {
		if _, err := parse_input([]byte(raw)); err == nil {
			t.Fatalf("No error for invalid input: %#v", raw)
		}
	}
	d, err := parse_input([]byte(`{"title": "t", "entries": [{"id": "1", "title": "a\u001b[31m\nb"}, {"id": "2", "title": "e\u0301", "label": "2", "mark": "m"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	expected := []Entry{{Id: "1", Title: "a␛[31m␤b"}, {Id: "2", Title: "é", Label: "2", Mark: "m"}}
	if diff := cmp.Diff(expected, d.Entries); diff != "" {
		t.Fatalf("Incorrect entries:\n%s", diff)
	}
}

//kitty:race
func TestChooseFromListFilter(t *testing.T) {
	h := new_test_handler(t, "2", "vim notes", "kitty docs", "KITTY", "héllo wörld 1")
	for i, label := range []string{"10", "2", "1", ""} {
		h.input.Entries[i].Label = label
	}
	for query, expected := range map[string][]string{
		"":     {"1", "2", "3", "4"},
		"ktd":  {"2"},
		"kitt": {"2", "3"},      // equal scores preserve input order
		"1":    {"3", "1", "4"}, // the label 1, then the label 10, then the title
		"10":   {"1"},
		"zzz":  nil,
	} {
		if err := h.set_query(query); err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(expected, h.shown_ids()); diff != "" {
			t.Errorf("Incorrect matches for %#v:\n%s", query, diff)
		}
	}
	if err := h.set_query("wör"); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]int{6, 7, 8}, h.matches[0].positions); diff != "" {
		t.Fatalf("Incorrect match positions:\n%s", diff)
	}
}

func TestChooseFromListSplitTitle(t *testing.T) {
	const family = "👨‍👩‍👧"
	for _, tc := range []struct {
		title     string
		positions []int
		width     int
		expected  string
	}{
		{"abcd", nil, 10, "abcd"},
		{"abcd", []int{0, 2, 3}, 10, "[a]b[cd]"},
		{"abcd", []int{0, 3}, 4, "[a]bc[d]"},
		{"abcd", []int{0, 3}, 3, "[a]b…"},
		{"abcd", nil, 1, "…"},
		{"abcd", nil, 0, ""},
		{"日本語", []int{1}, 5, "日[本]…"},
		{"日本語", nil, 4, "日…"},
		// Treat the family emoji as a single character for highlighting and truncation
		{"a" + family + "b", []int{2}, 10, "a[" + family + "]b"},
		{"a" + family + "b", []int{6}, 10, "a" + family + "[b]"},
		{"a" + family + "bc", nil, 3, "a…"},
	} {
		segments := split_title(tc.title, tc.positions, tc.width)
		actual, text := "", ""
		for _, s := range segments {
			text += s.text
			if s.matched {
				actual += "[" + s.text + "]"
			} else {
				actual += s.text
			}
		}
		if diff := cmp.Diff(tc.expected, actual); diff != "" {
			t.Errorf("Incorrect segments for %#v at width %d:\n%s", tc.title, tc.width, diff)
		}
		if w := wcswidth.Stringwidth(text); w > tc.width {
			t.Errorf("Incorrect width for %#v at width %d: %d", tc.title, tc.width, w)
		}
	}
}

//kitty:race
func TestChooseFromListKeys(t *testing.T) {
	h := new_test_handler(t, "2", "one", "two", "three", "four", "five", "six")
	press := func(key string) {
		t.Helper()
		ps := loop.ParseShortcut(key)
		ev := &loop.KeyEvent{Type: loop.PRESS, Key: ps.KeyName, Mods: ps.Mods}
		if err := h.on_key_event(ev); err != nil {
			t.Fatal(err)
		}
		if !ev.Handled {
			t.Fatalf("The key %s was not handled", key)
		}
	}
	check := func(id string, scroll_offset int) {
		t.Helper()
		if diff := cmp.Diff(id, h.matches[h.current].entry.Id); diff != "" {
			t.Fatalf("Incorrect selection:\n%s", diff)
		}
		if h.scroll_offset != scroll_offset {
			t.Fatalf("Incorrect scroll offset: %d != %d", h.scroll_offset, scroll_offset)
		}
	}
	check("2", 0)
	for _, x := range []struct {
		key, id       string
		scroll_offset int
	}{
		{"up", "1", 0}, {"up", "1", 0}, {"down", "2", 0}, {"ctrl+j", "3", 0}, {"ctrl+n", "4", 0}, {"down", "5", 1},
		{"ctrl+k", "4", 1}, {"ctrl+p", "3", 1}, {"end", "6", 2}, {"down", "6", 2}, {"page_up", "3", 2}, {"home", "1", 0},
		{"page_down", "4", 0},
	} {
		press(x.key)
		check(x.id, x.scroll_offset)
	}
	// Clearing the search should restore the initial selection, even after moving it
	if err := h.on_text("fi", true, false); err != nil {
		t.Fatal(err)
	}
	check("5", 0)
	press("backspace")
	if diff := cmp.Diff("f", h.query); diff != "" {
		t.Fatalf("Incorrect query:\n%s", diff)
	}
	press("escape")
	if h.query != "" {
		t.Fatalf("Query not cleared: %#v", h.query)
	}
	check("2", 0)
	if err := h.on_text("zzz", true, false); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"up", "down", "home", "end", "enter"} {
		press(key)
	}
	if h.result != nil {
		t.Fatalf("Unexpected result: %#v", h.result)
	}
}

//kitty:race
func TestChooseFromListPaste(t *testing.T) {
	h := new_test_handler(t, "", "one", "two words")
	for _, x := range []struct {
		text     string
		in_paste bool
	}{{"two", true}, {"\n", true}, {"words\n", true}, {"", false}} {
		if err := h.on_text(x.text, false, x.in_paste); err != nil {
			t.Fatal(err)
		}
	}
	if diff := cmp.Diff("two words", h.query); diff != "" {
		t.Fatalf("Incorrect query:\n%s", diff)
	}
	if diff := cmp.Diff([]string{"2"}, h.shown_ids()); diff != "" {
		t.Fatalf("Incorrect matches:\n%s", diff)
	}
	// Only trim trailing spaces on paste
	if err := h.on_text(" ", true, false); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff("two words ", h.query); diff != "" {
		t.Fatalf("Incorrect query:\n%s", diff)
	}
}

//kitty:race
func TestChooseFromListSizes(t *testing.T) {
	h := new_test_handler(t, "not present", "one", "日本語", "three", "four")
	h.input.Entries[1].Label, h.input.Entries[1].Mark, h.label_width = "12", "current", 2
	for _, query := range []string{"", "日", "zzz"} {
		for height := range uint(6) {
			for width := range uint(30) {
				if err := h.set_query(query); err != nil {
					t.Fatal(err)
				}
				if err := h.on_resize(h.screen_size, loop.ScreenSize{WidthCells: width, HeightCells: height}); err != nil {
					t.Fatal(err)
				}
				h.select_index(len(h.matches) - 1)
				if row := h.current - h.scroll_offset; len(h.matches) > 0 && h.results_height() > 0 && (row < 0 || row >= h.results_height()) {
					t.Fatalf("Selection not visible at %dx%d for %#v", width, height, query)
				}
			}
		}
	}
}

func TestChooseFromListMouse(t *testing.T) {
	h := new_test_handler(t, "", "one", "two", "three", "four", "five", "six")
	h.select_index(5)
	for y, expected := range []int{-1, 2, 3, 4, 5, -1} {
		if actual := h.index_at_row(y); actual != expected {
			t.Fatalf("Incorrect index at row %d: %d != %d", y, actual, expected)
		}
	}
	ev := &loop.MouseEvent{Event_type: loop.MOUSE_CLICK, Buttons: loop.LEFT_MOUSE_BUTTON}
	if err := h.on_mouse_event(ev); err != nil {
		t.Fatal(err)
	}
	if h.result != nil {
		t.Fatalf("Clicking the search bar chose: %#v", h.result)
	}
	ev.Cell.Y = 2
	if err := h.on_mouse_event(ev); err != nil {
		t.Fatal(err)
	}
	if h.result == nil || h.result.Id != "4" {
		t.Fatalf("Incorrect result of click: %#v", h.result)
	}
}
