// License: GPLv3 Copyright: 2026, Kovid Goyal, <kovid at kovidgoyal.net>

package choose_from_list

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/kovidgoyal/kitty/tools/cli"
	"github.com/kovidgoyal/kitty/tools/config"
	"github.com/kovidgoyal/kitty/tools/fzf"
	"github.com/kovidgoyal/kitty/tools/tty"
	"github.com/kovidgoyal/kitty/tools/tui"
	"github.com/kovidgoyal/kitty/tools/tui/loop"
	"github.com/kovidgoyal/kitty/tools/utils"
	"github.com/kovidgoyal/kitty/tools/wcswidth"
)

var _ = fmt.Print

// Keep these fields in sync with ListEntry in main.py
type Entry struct {
	Id    string `json:"id"`
	Title string `json:"title"`
	Label string `json:"label"`
	Mark  string `json:"mark"`
}

type InputData struct {
	Title    string  `json:"title"`
	Entries  []Entry `json:"entries"`
	Selected string  `json:"selected"`
}

func parse_input(raw []byte) (ans *InputData, err error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("no list received on STDIN")
	}
	ans = &InputData{}
	if err = json.Unmarshal(raw, ans); err != nil {
		return nil, fmt.Errorf("failed to parse input data: %w", err)
	}
	ans.Title = utils.SanitizeName(ans.Title)
	for i := range ans.Entries {
		e := &ans.Entries[i]
		// Use the same normalization as the matcher so the highlights line up
		e.Title = norm.NFC.String(utils.SanitizeName(e.Title))
		e.Label, e.Mark = utils.SanitizeName(e.Label), utils.SanitizeName(e.Mark)
	}
	return
}

type label_match int

const (
	label_not_matched label_match = iota
	label_has_prefix
	label_is_equal
)

func match_label(label, query string) label_match {
	label, query = strings.ToLower(label), strings.ToLower(query)
	switch {
	case label == query:
		return label_is_equal
	case strings.HasPrefix(label, query):
		return label_has_prefix
	}
	return label_not_matched
}

type match struct {
	entry     *Entry
	label     label_match
	score     uint
	positions []int // sorted rune offsets in the title
}

// Rank exact labels ahead of label prefixes, then sort the remaining
// matches by title score. Preserve input order for ties.
func filter_entries(entries []Entry, query string, matcher *fzf.FuzzyMatcher) ([]match, error) {
	ans := make([]match, 0, len(entries))
	if query == "" {
		for i := range entries {
			ans = append(ans, match{entry: &entries[i]})
		}
		return ans, nil
	}
	titles := utils.Map(func(e Entry) string { return e.Title }, entries)
	scores, err := matcher.ScoreWithCache(titles, query)
	if err != nil {
		return nil, err
	}
	for i, s := range scores {
		label := match_label(entries[i].Label, query)
		if label != label_not_matched || s.Score > 0 {
			ans = append(ans, match{
				entry: &entries[i], label: label, score: s.Score, positions: slices.Sorted(slices.Values(s.Positions))})
		}
	}
	slices.SortStableFunc(ans, func(a, b match) int {
		if c := cmp.Compare(b.label, a.label); c != 0 || a.label != label_not_matched {
			return c
		}
		return cmp.Compare(b.score, a.score)
	})
	return ans, nil
}

type segment struct {
	text    string
	matched bool
}

// Highlight the whole grapheme if any of its runes match. Truncate only
// at grapheme boundaries.
func split_title(title string, positions []int, width int) (ans []segment) {
	if wcswidth.Stringwidth(title) > width {
		if width < 1 {
			return
		}
		title = wcswidth.TruncateToVisualLength(title, width-1) + "…"
	}
	pos := 0
	for g := range wcswidth.IteratorOverGraphemes(title) {
		end := pos + utf8.RuneCountInString(g)
		idx, _ := slices.BinarySearch(positions, pos)
		matched := idx < len(positions) && positions[idx] < end
		if n := len(ans); n > 0 && ans[n-1].matched == matched {
			ans[n-1].text += g
		} else {
			ans = append(ans, segment{g, matched})
		}
		pos = end
	}
	return
}

const results_start_y = 2 // row 1 is the search bar

type handler struct {
	lp                 *loop.Loop
	screen_size        loop.ScreenSize
	input              *InputData
	label_width        int // in cells
	matcher            *fzf.FuzzyMatcher
	matches            []match
	query              string
	current            int // index into matches
	scroll_offset      int
	result             *Entry
	shortcut_tracker   config.ShortcutTracker
	keyboard_shortcuts []*config.KeyAction
}

func new_handler(lp *loop.Loop, input *InputData, conf *Config) (*handler, error) {
	h := &handler{
		lp: lp, input: input, matcher: fzf.NewFuzzyMatcher(fzf.DEFAULT_SCHEME), keyboard_shortcuts: conf.KeyboardShortcuts,
	}
	for _, e := range input.Entries {
		h.label_width = max(h.label_width, wcswidth.Stringwidth(e.Label))
	}
	return h, h.set_query("")
}

func (h *handler) initialize() (string, error) {
	sz, err := h.lp.ScreenSize()
	if err != nil {
		return "", err
	}
	h.screen_size = sz
	h.lp.SetCursorVisible(true)
	h.lp.SetCursorShape(loop.BAR_CURSOR, true)
	h.lp.AllowLineWrapping(false)
	h.lp.SetWindowTitle(h.input.Title)
	h.lp.StartBracketedPaste()
	h.draw_screen()
	return "", nil
}

// Clearing the search restores the initial selection.
func (h *handler) set_query(query string) (err error) {
	h.query = query
	if h.matches, err = filter_entries(h.input.Entries, query, h.matcher); err != nil {
		return err
	}
	h.current, h.scroll_offset = 0, 0
	if query == "" {
		h.current = max(0, slices.IndexFunc(h.matches, func(m match) bool { return m.entry.Id == h.input.Selected }))
	}
	return nil
}

func (h *handler) change_query(query string) error {
	if err := h.set_query(query); err != nil {
		return err
	}
	h.draw_screen()
	return nil
}

// Reserve a row each for the search bar and footer
func (h *handler) results_height() int { return max(0, int(h.screen_size.HeightCells)-2) }

func (h *handler) draw_screen() {
	h.lp.StartAtomicUpdate()
	defer h.lp.EndAtomicUpdate()
	h.lp.ClearScreen()
	width, height := int(h.screen_size.WidthCells), int(h.screen_size.HeightCells)

	h.lp.MoveCursorTo(1, results_start_y)
	if len(h.matches) == 0 && h.query != "" && h.results_height() > 0 {
		h.lp.PrintStyled("italic dim", wcswidth.TruncateToVisualLength("  No matches found", width))
	}
	h.scroll_to_current()
	for y, m := range h.matches[h.scroll_offset:min(len(h.matches), h.scroll_offset+h.results_height())] {
		h.lp.MoveCursorTo(1, results_start_y+y)
		h.draw_match(m, width, h.scroll_offset+y == h.current)
	}
	if height > 1 {
		h.lp.MoveCursorTo(1, height)
		h.draw_footer(width)
	}
	h.draw_search_bar(width) // draw last to leave the cursor in the search bar
}

func (h *handler) draw_search_bar(width int) {
	h.lp.MoveCursorTo(1, 1)
	h.lp.PrintStyled("fg=bright-yellow", "> ")
	available := max(0, width-3)
	if h.query == "" {
		h.lp.PrintStyled("dim", wcswidth.TruncateToVisualLength(h.input.Title, available))
		h.lp.MoveCursorTo(3, 1)
		return
	}
	// Keep the end of the query visible as the user types
	g := wcswidth.SplitIntoGraphemes(h.query)
	start, used := len(g), 0
	for start > 0 {
		w := wcswidth.Stringwidth(g[start-1])
		if used+w > available {
			break
		}
		used += w
		start--
	}
	h.lp.QueueWriteString(strings.Join(g[start:], ""))
}

func (h *handler) draw_footer(width int) {
	x := 0
	add := func(style, text string) {
		text, w := wcswidth.TruncateToVisualLengthWithWidth(text, width-x)
		h.lp.PrintStyled(style, text)
		x += w
	}
	const key, plain = "fg=bright-yellow", "fg=none"
	add(plain, " ")
	if h.query != "" {
		add("dim", fmt.Sprintf("%d/%d  ", len(h.matches), len(h.input.Entries)))
	}
	add(key, "[Enter]")
	add(plain, " Select  ")
	add(key, "[Esc]")
	add(plain, utils.IfElse(h.query == "", " Quit  ", " Clear  "))
	add(key, "↑↓")
	add(plain, " Navigate")
}

func (h *handler) draw_match(m match, width int, is_current bool) {
	base, reverse := "fg=none", ""
	if is_current {
		base, reverse = "reverse", " reverse"
	}
	matched := "fg=bright-yellow" + reverse
	x := 0
	add := func(style, text string) {
		h.lp.PrintStyled(style, text)
		x += wcswidth.Stringwidth(text)
	}
	add(base, wcswidth.TruncateToVisualLength("  ", width))
	// Leave at least one cell for the title when adding the label and mark
	if h.label_width > 0 && x+h.label_width+2 < width {
		add(base, strings.Repeat(" ", h.label_width-wcswidth.Stringwidth(m.entry.Label)))
		add(utils.IfElse(m.label != label_not_matched, matched, "fg=green"+reverse), m.entry.Label)
		add(base, "  ")
	}
	mark := ""
	if m.entry.Mark != "" {
		mark = " (" + m.entry.Mark + ")"
	}
	mark_width := wcswidth.Stringwidth(mark)
	if x+mark_width >= width {
		mark, mark_width = "", 0
	}
	for _, s := range split_title(m.entry.Title, m.positions, width-x-mark_width) {
		add(utils.IfElse(s.matched, matched, base), s.text)
	}
	if mark != "" {
		add("dim"+reverse, mark)
	}
	if is_current && x < width {
		add(base, strings.Repeat(" ", width-x))
	}
}

// Scroll just enough to bring the selection into view
func (h *handler) scroll_to_current() {
	height := h.results_height()
	h.scroll_offset = min(h.scroll_offset, h.current)
	h.scroll_offset = max(h.scroll_offset, h.current-height+1)
	h.scroll_offset = max(0, min(h.scroll_offset, len(h.matches)-height))
}

func (h *handler) select_index(idx int) {
	h.current = max(0, min(idx, len(h.matches)-1))
	h.draw_screen()
}

func (h *handler) finish() {
	if h.current >= len(h.matches) {
		h.lp.Beep()
		return
	}
	h.result = h.matches[h.current].entry
	h.lp.Quit(0)
}

func (h *handler) on_key_event(ev *loop.KeyEvent) error {
	if ac := h.shortcut_tracker.Match(ev, h.keyboard_shortcuts); ac != nil {
		ev.Handled = true
		switch ac.Name {
		case "selection_up":
			h.select_index(h.current - 1)
		case "selection_down":
			h.select_index(h.current + 1)
		}
		return nil
	}
	switch {
	case ev.MatchesPressOrRepeat("escape"):
		ev.Handled = true
		if h.query != "" {
			return h.change_query("")
		}
		h.lp.Quit(0)
	case ev.MatchesPressOrRepeat("enter"):
		ev.Handled = true
		h.finish()
	case ev.MatchesPressOrRepeat("up"):
		ev.Handled = true
		h.select_index(h.current - 1)
	case ev.MatchesPressOrRepeat("down"):
		ev.Handled = true
		h.select_index(h.current + 1)
	case ev.MatchesPressOrRepeat("page_up"):
		ev.Handled = true
		h.select_index(h.current - max(1, h.results_height()-1))
	case ev.MatchesPressOrRepeat("page_down"):
		ev.Handled = true
		h.select_index(h.current + max(1, h.results_height()-1))
	case ev.MatchesPressOrRepeat("home"):
		ev.Handled = true
		h.select_index(0)
	case ev.MatchesPressOrRepeat("end"):
		ev.Handled = true
		h.select_index(len(h.matches) - 1)
	case ev.MatchesPressOrRepeat("backspace"):
		ev.Handled = true
		if h.query == "" {
			h.lp.Beep()
			return nil
		}
		g := wcswidth.SplitIntoGraphemes(h.query)
		return h.change_query(strings.Join(g[:len(g)-1], ""))
	}
	return nil
}

func (h *handler) on_text(text string, from_key_event bool, in_bracketed_paste bool) error {
	if !from_key_event && !in_bracketed_paste && (text == "\r" || text == "\n") {
		// Enter was pressed before the terminal was set up to report key events
		h.finish()
		return nil
	}
	h.query += utils.ReplaceC1Controls(utils.ReplaceControlCodes(text, " ", " "))
	if in_bracketed_paste {
		return nil // filter once at the end of the paste
	}
	if text == "" {
		// Newlines in pasted text have been converted to spaces
		h.query = strings.TrimRight(h.query, " ")
	}
	return h.change_query(h.query)
}

func (h *handler) on_resize(old_size, new_size loop.ScreenSize) error {
	h.screen_size = new_size
	h.draw_screen()
	return nil
}

// Convert a zero-based mouse row to an index in matches, or -1 outside the list
func (h *handler) index_at_row(y int) int {
	row := y + 1 - results_start_y
	if row < 0 || row >= h.results_height() || h.scroll_offset+row >= len(h.matches) {
		return -1
	}
	return h.scroll_offset + row
}

func (h *handler) on_mouse_event(ev *loop.MouseEvent) error {
	idx := h.index_at_row(ev.Cell.Y)
	switch ev.Event_type {
	case loop.MOUSE_CLICK:
		if idx > -1 && ev.Buttons&loop.LEFT_MOUSE_BUTTON != 0 {
			h.current = idx
			h.finish()
		}
	case loop.MOUSE_MOVE:
		h.lp.ClearPointerShapes()
		if idx > -1 {
			h.lp.PushPointerShape(loop.POINTER_POINTER)
		}
	}
	return nil
}

func load_config() (*Config, error) {
	ans := NewConfig()
	p := config.ConfigParser{LineHandler: ans.Parse}
	if err := p.LoadConfig("choose-from-list.conf", nil, nil); err != nil {
		return nil, err
	}
	ans.KeyboardShortcuts = config.ResolveShortcuts(ans.KeyboardShortcuts)
	return ans, nil
}

func main(cmd *cli.Command, opts *Options, args []string) (rc int, err error) {
	if tty.IsTerminal(os.Stdin.Fd()) {
		return 1, fmt.Errorf("The list to choose from must be supplied as JSON on STDIN, see https://sw.kovidgoyal.net/kitty/kittens/choose-from-list/")
	}
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		return 1, fmt.Errorf("failed to read stdin: %w", err)
	}
	input, err := parse_input(raw)
	if err != nil {
		return 1, err
	}
	conf, err := load_config()
	if err != nil {
		return 1, err
	}
	output := tui.KittenOutputSerializer()
	lp, err := loop.New()
	if err != nil {
		return 1, err
	}
	h, err := new_handler(lp, input, conf)
	if err != nil {
		return 1, err
	}
	lp.MouseTrackingMode(loop.FULL_MOUSE_TRACKING)
	lp.OnInitialize = h.initialize
	lp.OnKeyEvent = h.on_key_event
	lp.OnText = h.on_text
	lp.OnResize = h.on_resize
	lp.OnMouseEvent = h.on_mouse_event

	if err = lp.Run(); err != nil {
		return 1, err
	}
	if ds := lp.DeathSignalName(); ds != "" {
		fmt.Fprintln(os.Stderr, "Killed by signal:", ds) // STDOUT is only for the result
		lp.KillIfSignalled()
		return 1, nil
	}
	if h.result != nil {
		s, err := output(map[string]string{"id": h.result.Id})
		if err != nil {
			return 1, err
		}
		fmt.Println(s)
	}
	return lp.ExitCode(), nil
}

func EntryPoint(parent *cli.Command) {
	create_cmd(parent, main)
}
