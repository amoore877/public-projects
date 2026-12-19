// Package tui is the Bubble Tea front end: a searchable list of tables, a
// result pane, a history of results and the expansion tree of the chosen
// result, where one nested part can be rolled again. Its look follows
// dm-combat-tracker's TUI: box-drawn panes, bold titles, reversed
// selection and a faint key-hint line.
package tui

import (
	"fmt"
	"math/rand/v2"
	"os/exec"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amoore877/public-projects/tables/internal/table"
)

const (
	defaultWidth  = 80
	defaultHeight = 24
	minWidth      = 50
	minHeight     = 14
)

type pane int

const (
	paneList pane = iota
	paneHistory
	paneTree
)

type msgLevel int

const (
	levelInfo msgLevel = iota
	levelWarn
	levelError
)

// Model is the Bubble Tea model.
type Model struct {
	set  *table.Set
	dir  string
	seed uint64
	rng  *rand.Rand

	width, height int
	focus         pane
	help          bool
	helpOff       int

	// table list
	filtered  []string
	sel       int
	listOff   int
	searching bool
	query     string

	// results, oldest first
	history []*table.Node
	hsel    int
	histOff int

	// expansion tree of history[hsel]
	rows    []table.Row
	tsel    int
	treeOff int

	msg   string
	level msgLevel

	// Clip copies text to the system clipboard natively. The model also
	// sends OSC 52, which most modern terminals honour; this covers the
	// ones that don't. Tests replace it.
	Clip func(string) error
}

// New returns a model over s. seed starts the dice, so a session can be
// repeated.
func New(s *table.Set, dir string, seed uint64) *Model {
	m := &Model{set: s, dir: dir, seed: seed, rng: table.NewRand(seed), width: defaultWidth, height: defaultHeight, Clip: nativeCopy}
	m.refilter()
	return m
}

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd { return nil }

// History is every result so far, oldest first.
func (m *Model) History() []*table.Node { return m.history }

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.clampAll()
	case tea.PasteMsg:
		if m.searching {
			m.query += oneLine(msg.Content)
			m.refilter()
		}
	case tea.KeyPressMsg:
		return m, m.key(msg)
	}
	return m, nil
}

func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if k == "ctrl+c" {
		return tea.Quit
	}
	if m.width < minWidth || m.height < minHeight {
		if k == "q" {
			return tea.Quit
		}
		return nil
	}
	if m.help {
		switch k {
		case "up", "k":
			m.helpOff = max(0, m.helpOff-1)
		case "down", "j":
			m.helpOff++
			m.clampHelp()
		case "pgup":
			m.helpOff = max(0, m.helpOff-max(1, m.height-3))
		case "pgdown":
			m.helpOff += max(1, m.height-3)
			m.clampHelp()
		default:
			m.help = false
			m.helpOff = 0
		}
		return nil
	}
	if m.searching {
		m.searchKey(msg)
		return nil
	}
	m.msg = ""
	switch k {
	case "q":
		return tea.Quit
	case "?":
		m.help = true
		return nil
	case "tab":
		m.setFocus((m.focus + 1) % 3)
		return nil
	case "shift+tab":
		m.setFocus((m.focus + 2) % 3)
		return nil
	case "c":
		if n := m.current(); n != nil {
			return m.copy(n.Text(), "result")
		}
		m.warn("Nothing to copy yet: roll first")
		return nil
	case "esc":
		if m.query != "" {
			m.query = ""
			m.refilter()
		}
		return nil
	}
	switch m.focus {
	case paneList:
		return m.listKey(k)
	case paneHistory:
		return m.historyKey(k)
	default:
		return m.treeKey(k)
	}
}

func (m *Model) setFocus(p pane) {
	if p != paneList && len(m.history) == 0 {
		m.warn("No results yet: pick a table and press enter")
		return
	}
	m.focus = p
}

func (m *Model) searchKey(msg tea.KeyPressMsg) {
	switch msg.String() {
	case "esc":
		m.searching, m.query = false, ""
	case "enter":
		m.searching = false
	case "backspace":
		if r := []rune(m.query); len(r) > 0 {
			m.query = string(r[:len(r)-1])
		}
	case "up":
		m.sel--
	case "down":
		m.sel++
	default:
		if msg.Text != "" {
			m.query += msg.Text
		}
	}
	m.refilter()
}

func (m *Model) listKey(k string) tea.Cmd {
	switch k {
	case "up", "k":
		m.sel--
	case "down", "j":
		m.sel++
	case "pgup":
		m.sel -= m.listRows()
	case "pgdown":
		m.sel += m.listRows()
	case "home", "g":
		m.sel = 0
	case "end", "G":
		m.sel = len(m.filtered) - 1
	case "/":
		m.searching = true
	case "enter", "r", "space", " ":
		m.rollSelected()
	}
	m.clampAll()
	return nil
}

func (m *Model) historyKey(k string) tea.Cmd {
	switch k {
	case "up", "k":
		m.selectHistory(m.hsel + 1) // newest is drawn first
	case "down", "j":
		m.selectHistory(m.hsel - 1)
	case "home", "g":
		m.selectHistory(len(m.history) - 1)
	case "end", "G":
		m.selectHistory(0)
	case "enter":
		m.focus = paneTree
	case "r":
		if n := m.current(); n != nil {
			m.roll(n.Table)
		}
	case "x", "delete":
		m.history = append(m.history[:m.hsel], m.history[m.hsel+1:]...)
		if len(m.history) == 0 {
			m.focus = paneList
		}
		m.selectHistory(min(m.hsel, len(m.history)-1))
		m.info("Removed from history")
	}
	m.clampAll()
	return nil
}

func (m *Model) treeKey(k string) tea.Cmd {
	switch k {
	case "up", "k":
		m.tsel--
	case "down", "j":
		m.tsel++
	case "home", "g":
		m.tsel = 0
	case "end", "G":
		m.tsel = len(m.rows) - 1
	case "r", "enter", "space", " ":
		m.rerollSelected()
	case "C", "y":
		if m.tsel < len(m.rows) {
			return m.copy(m.rows[m.tsel].Node.Text(), "part")
		}
	}
	m.clampAll()
	return nil
}

func (m *Model) rollSelected() {
	if len(m.filtered) == 0 {
		m.warn("No table matches the search")
		return
	}
	m.roll(m.filtered[m.sel])
}

func (m *Model) roll(name string) {
	n, err := m.set.Roll(name, m.rng)
	if err != nil {
		m.fail(err)
		return
	}
	m.history = append(m.history, n)
	m.selectHistory(len(m.history) - 1)
	m.info("Rolled on " + name)
}

func (m *Model) rerollSelected() {
	if m.tsel >= len(m.rows) {
		return
	}
	n := m.rows[m.tsel].Node
	if err := m.set.Reroll(n, m.rng); err != nil {
		m.fail(err)
		return
	}
	m.rows = table.Flatten(m.history[m.hsel])
	for i, r := range m.rows {
		if r.Node == n {
			m.tsel = i
		}
	}
	what := n.Table
	if n.Kind == table.Dice {
		what = n.Src
	}
	m.info("Re-rolled " + what)
}

func (m *Model) selectHistory(i int) {
	if len(m.history) == 0 {
		m.hsel, m.rows, m.tsel, m.treeOff = 0, nil, 0, 0
		return
	}
	i = max(0, min(i, len(m.history)-1))
	if i != m.hsel || m.rows == nil || m.rows[0].Node != m.history[i] {
		m.hsel = i
		m.rows = table.Flatten(m.history[i])
		m.tsel, m.treeOff = 0, 0
	}
}

func (m *Model) current() *table.Node {
	if len(m.history) == 0 {
		return nil
	}
	return m.history[m.hsel]
}

func (m *Model) copy(text, what string) tea.Cmd {
	clip := m.Clip
	m.info(fmt.Sprintf("Copied %s: %s", what, text))
	return tea.Batch(tea.SetClipboard(text), func() tea.Msg {
		if clip != nil {
			_ = clip(text)
		}
		return nil
	})
}

// refilter keeps the tables whose name or title contains every word of the
// query, in name order.
func (m *Model) refilter() {
	words := strings.Fields(strings.ToLower(m.query))
	m.filtered = m.filtered[:0]
	for _, name := range m.set.Names() {
		t, _ := m.set.Table(name)
		hay := strings.ToLower(name + " " + t.Title)
		ok := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				ok = false
				break
			}
		}
		if ok {
			m.filtered = append(m.filtered, name)
		}
	}
	m.clampAll()
}

func (m *Model) info(s string) { m.msg, m.level = s, levelInfo }
func (m *Model) warn(s string) { m.msg, m.level = s, levelWarn }
func (m *Model) fail(err error) {
	m.msg, m.level = err.Error(), levelError
}

// --- layout ------------------------------------------------------------------

type layout struct {
	leftW, rightW         int
	bodyH                 int
	resultH, histH, treeH int
}

func (m *Model) layout() layout {
	l := layout{bodyH: m.height - 3}
	l.leftW = max(18, min(32, m.width/3))
	l.rightW = m.width - l.leftW
	inner := l.rightW - 2
	lines := 1
	if n := m.current(); n != nil {
		lines = len(wrap(n.Text(), inner))
	}
	l.resultH = 2 + max(1, min(lines, 5, l.bodyH/3-2))
	l.histH = 2 + max(1, min(len(m.history), (l.bodyH-l.resultH)/3-2))
	l.treeH = l.bodyH - l.resultH - l.histH
	return l
}

func (m *Model) listRows() int {
	n := m.layout().bodyH - 2
	if m.searching || m.query != "" {
		n--
	}
	return max(1, n)
}

func (m *Model) clampAll() {
	m.sel = max(0, min(m.sel, len(m.filtered)-1))
	rows := m.listRows()
	m.listOff = scroll(m.listOff, m.sel, rows, len(m.filtered))
	l := m.layout()
	if len(m.history) > 0 {
		m.hsel = max(0, min(m.hsel, len(m.history)-1))
		pos := len(m.history) - 1 - m.hsel // drawn newest first
		m.histOff = scroll(m.histOff, pos, l.histH-2, len(m.history))
	}
	m.tsel = max(0, min(m.tsel, len(m.rows)-1))
	m.treeOff = scroll(m.treeOff, m.tsel, l.treeH-2, len(m.rows))
	m.clampHelp()
}

func (m *Model) helpLines() []string {
	lines := append([]string{}, helpText...)
	lines = append(lines, "", "Press any key to go back (↑/↓ to scroll).")
	return lines
}

func (m *Model) clampHelp() {
	rows := max(1, m.height-2)
	maxOff := max(0, len(m.helpLines())-rows)
	m.helpOff = max(0, min(m.helpOff, maxOff))
}

// scroll keeps sel inside a window of n rows starting at off.
func scroll(off, sel, n, total int) int {
	n = max(1, n)
	if sel < off {
		off = sel
	}
	if sel >= off+n {
		off = sel - n + 1
	}
	return max(0, min(off, total-n))
}

// --- view ----------------------------------------------------------------------

var (
	styleTitle    = lipgloss.NewStyle().Bold(true)
	styleSelected = lipgloss.NewStyle().Reverse(true)
	styleDimSel   = lipgloss.NewStyle().Bold(true)
	styleHint     = lipgloss.NewStyle().Faint(true)
	styleWarn     = lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	styleError    = lipgloss.NewStyle().Foreground(lipgloss.Red).Bold(true)
	styleBorder   = lipgloss.NewStyle().Faint(true)
	styleSearch   = lipgloss.NewStyle().Foreground(lipgloss.Magenta)
)

// View implements tea.Model.
func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = "tables"
	return v
}

func (m *Model) render() string {
	if m.width < minWidth || m.height < minHeight {
		return fit(fmt.Sprintf(" Make the terminal at least %d×%d (it is %d×%d) · q quit", minWidth, minHeight, m.width, m.height), m.width)
	}
	if m.help {
		return m.renderHelp()
	}
	l := m.layout()
	left := m.renderList(l)
	right := append(append(m.renderResult(l), m.renderHistory(l)...), m.renderTree(l)...)
	var b strings.Builder
	b.WriteString(m.title() + "\n")
	for i := range l.bodyH {
		b.WriteString(left[i] + right[i] + "\n")
	}
	b.WriteString(m.statusLine() + "\n")
	b.WriteString(styleHint.Render(fit(m.hints(), m.width)))
	return b.String()
}

func (m *Model) title() string {
	left := fmt.Sprintf(" tables ─ %d tables in %s", len(m.set.Names()), m.dir)
	right := fmt.Sprintf("seed %d ", m.seed)
	room := m.width - ansi.StringWidth(right)
	if ansi.StringWidth(left)+2 > room {
		return styleTitle.Render(fit(left, m.width))
	}
	return styleTitle.Render(fit(left, room)) + styleHint.Render(right)
}

func (m *Model) renderList(l layout) []string {
	var lines []string
	if m.searching || m.query != "" {
		cursor := ""
		if m.searching {
			cursor = "▏"
		}
		lines = append(lines, styleSearch.Render(fit(" / "+m.query+cursor, l.leftW-2)))
	}
	rows := m.listRows()
	if len(m.filtered) == 0 {
		lines = append(lines, styleHint.Render(fit(" no match", l.leftW-2)))
	}
	end := min(len(m.filtered), m.listOff+rows)
	for i := m.listOff; i < end; i++ {
		t, _ := m.set.Table(m.filtered[i])
		kind := t.Kind()
		nameW := l.leftW - 2 - 2 - ansi.StringWidth(kind) - 1
		text := " " + padRight(fit(t.Name, nameW), nameW) + " " + kind + " "
		if ansi.StringWidth(text) > l.leftW-2 {
			text = " " + t.Name
		}
		lines = append(lines, m.selStyle(i == m.sel, paneList)(fit(text, l.leftW-2)))
	}
	label := "Tables"
	if len(m.filtered) != len(m.set.Names()) {
		label = fmt.Sprintf("Tables %d/%d", len(m.filtered), len(m.set.Names()))
	}
	return box(label, lines, l.leftW, l.bodyH, m.focus == paneList)
}

func (m *Model) renderResult(l layout) []string {
	n := m.current()
	if n == nil {
		return box("Result", []string{styleHint.Render(" Pick a table and press enter to roll")}, l.rightW, l.resultH, false)
	}
	lines := wrap(n.Text(), l.rightW-3)
	if len(lines) > l.resultH-2 {
		lines = lines[:l.resultH-2]
		lines[len(lines)-1] = ansi.Truncate(lines[len(lines)-1], l.rightW-4, "") + "…"
	}
	for i := range lines {
		lines[i] = " " + lines[i]
	}
	t, _ := m.set.Table(n.Table)
	return box("Result ─ "+t.Title, lines, l.rightW, l.resultH, false)
}

func (m *Model) renderHistory(l layout) []string {
	var lines []string
	rows := l.histH - 2
	for pos := m.histOff; pos < min(len(m.history), m.histOff+rows); pos++ {
		i := len(m.history) - 1 - pos
		n := m.history[i]
		text := fmt.Sprintf(" %d %s: %s", i+1, n.Table, oneLine(n.Text()))
		lines = append(lines, m.selStyle(i == m.hsel, paneHistory)(fit(text, l.rightW-2)))
	}
	if len(lines) == 0 {
		lines = append(lines, styleHint.Render(" (empty)"))
	}
	return box(fmt.Sprintf("History %d", len(m.history)), lines, l.rightW, l.histH, m.focus == paneHistory)
}

func (m *Model) renderTree(l layout) []string {
	var lines []string
	rows := l.treeH - 2
	for i := m.treeOff; i < min(len(m.rows), m.treeOff+rows); i++ {
		r := m.rows[i]
		text := " " + r.Prefix + oneLine(r.Describe(m.set))
		lines = append(lines, m.selStyle(i == m.tsel, paneTree)(fit(text, l.rightW-2)))
	}
	return box("Tree", lines, l.rightW, l.treeH, m.focus == paneTree)
}

// selStyle renders the selected row reversed in the focused pane and bold
// in the others, so the selection is visible everywhere.
func (m *Model) selStyle(selected bool, p pane) func(string) string {
	switch {
	case selected && m.focus == p:
		return func(s string) string { return styleSelected.Render(s) }
	case selected:
		return func(s string) string { return styleDimSel.Render(s) }
	}
	return func(s string) string { return s }
}

func (m *Model) statusLine() string {
	style := styleHint
	switch m.level {
	case levelWarn:
		style = styleWarn
	case levelError:
		style = styleError
	}
	text := m.msg
	if text == "" && m.searching {
		text = "Type to filter · enter keep · esc clear"
	}
	return style.Render(fit(" "+oneLine(text), m.width))
}

func (m *Model) hints() string {
	var keys []string
	switch {
	case m.searching:
		keys = []string{"type filter", "↑↓ move", "enter done", "esc clear"}
	case m.focus == paneList:
		keys = []string{"enter roll", "/ search", "↑↓ move", "tab panes", "c copy"}
	case m.focus == paneHistory:
		keys = []string{"↑↓ pick", "enter tree", "r roll again", "c copy", "x remove", "tab panes"}
	default:
		keys = []string{"r re-roll part", "↑↓ move", "C copy part", "c copy all", "tab panes"}
	}
	for {
		s := " " + strings.Join(append(keys[:len(keys):len(keys)], "? help", "q quit"), " · ")
		if ansi.StringWidth(s) <= m.width || len(keys) == 0 {
			return s
		}
		keys = keys[:len(keys)-1]
	}
}

var helpText = []string{
	"Tables list",
	"  ↑/↓ j/k, pgup/pgdn, g/G   move",
	"  /                         search names and titles (esc clears)",
	"  enter, r, space           roll on the table",
	"History",
	"  ↑/↓                       choose a result (newest on top)",
	"  enter                     show its tree",
	"  r                         roll the same table again",
	"  x                         remove from history",
	"Tree",
	"  ↑/↓                       choose a part",
	"  r, enter                  re-roll that part only (the top line re-rolls all)",
	"  C or y                    copy that part's text",
	"Anywhere",
	"  tab / shift+tab           switch pane",
	"  c                         copy the selected result",
	"  ?                         this help · q, ctrl+c quit",
	"",
	"Copying uses the terminal (OSC 52) and pbcopy, wl-copy, xclip or xsel when present.",
}

func (m *Model) renderHelp() string {
	lines := m.helpLines()
	m.clampHelp()
	if m.helpOff < len(lines) {
		lines = lines[m.helpOff:]
	}
	return strings.Join(box("Help", indent(lines), m.width, m.height, true), "\n")
}

var oneLineReplacer = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ")

func oneLine(s string) string {
	return oneLineReplacer.Replace(s)
}

func indent(ls []string) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = " " + l
	}
	return out
}

// --- drawing helpers -------------------------------------------------------------

// box draws lines inside a w×h border titled title. Lines are cut or padded
// to fit; ANSI styling inside them is kept.
func box(title string, lines []string, w, h int, focused bool) []string {
	inner := w - 2
	label := " " + title + " "
	if ansi.StringWidth(label) > inner {
		label = ansi.Truncate(label, inner, "")
	}
	ts := styleHint
	bs := styleBorder
	if focused {
		ts, bs = styleTitle, lipgloss.NewStyle()
	}
	top := bs.Render("┌") + ts.Render(label) + bs.Render(strings.Repeat("─", inner-ansi.StringWidth(label))+"┐")
	out := []string{top}
	for i := range h - 2 {
		s := ""
		if i < len(lines) {
			s = lines[i]
		}
		out = append(out, bs.Render("│")+padRight(ansi.Truncate(s, inner, "…"), inner)+bs.Render("│"))
	}
	out = append(out, bs.Render("└"+strings.Repeat("─", inner)+"┘"))
	return out
}

func padRight(s string, w int) string {
	if d := w - ansi.StringWidth(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

// fit cuts s to w cells with an ellipsis, or pads it to w.
func fit(s string, w int) string {
	if ansi.StringWidth(s) > w {
		return ansi.Truncate(s, w, "…")
	}
	return padRight(s, w)
}

func wrap(s string, w int) []string {
	return strings.Split(ansi.Wrap(s, max(1, w), ""), "\n")
}

// nativeCopy pipes text to the platform's clipboard tool, if there is one.
func nativeCopy(text string) error {
	var cmds [][]string
	switch runtime.GOOS {
	case "darwin":
		cmds = [][]string{{"pbcopy"}}
	case "windows":
		cmds = [][]string{{"clip"}}
	default:
		cmds = [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}}
	}
	for _, c := range cmds {
		if _, err := exec.LookPath(c[0]); err != nil {
			continue
		}
		cmd := exec.Command(c[0], c[1:]...)
		cmd.Stdin = strings.NewReader(text)
		return cmd.Run()
	}
	return fmt.Errorf("no clipboard tool found")
}
