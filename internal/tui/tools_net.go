package tui

import (
	"cmp"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/albertovincenzi/bignami/internal/scripts"
	"github.com/albertovincenzi/bignami/internal/shell"
)

var netLocalProduct = product{name: "LAN", desc: "devices: IP, MAC, name, vendor", icon: "⇄", color: cNet, items: netLocalItems}

// The device screen is a table over the whole width: item.cols holds these columns.
// The s key sorts by the first sortableCols of them; MAC is not sortable.
var deviceCols = []string{"IP", "NAME", "VENDOR", "MAC"}

const sortableCols = 3

const devicesHead = 3 // the lines above the rows: title, blank, column names

func netLocalItems() []list.Item {
	a := cmdItem("⇄", cNet)
	return []list.Item{
		a("Devices", "a table of the LAN (the scan takes a few seconds)", func(m *model) tea.Cmd { return m.devices() }),
	}
}

func (m *model) devices() tea.Cmd {
	env := m.toolEnv()
	m.devSort = 0
	return m.load("Devices", func() ([]list.Item, error) {
		s, err := shell.Output(env, "sh", "-c", scripts.NetDevicesRows)
		if err != nil {
			return nil, err
		}
		items := deviceItems(s)
		if len(items) == 0 {
			return nil, fmt.Errorf("no devices found")
		}
		return items, nil
	})
}

// deviceItems reads the rows of NetDevicesRows: IP, MAC, name, vendor, in IP order.
func deviceItems(rows string) []list.Item {
	var items []list.Item
	for _, ln := range strings.Split(strings.TrimSpace(rows), "\n") {
		f := strings.Split(ln, "\t")
		if len(f) != 4 {
			continue
		}
		ip, mac, name, vendor := f[0], f[1], f[2], f[3]
		ping, err := scripts.NetDeviceScript(ip, mac, name, vendor)
		if err != nil {
			continue // not an IP address: the sort needs one
		}
		cols := []string{ip, name, vendor, mac}
		items = append(items, item{title: strings.Join(cols, " "), cols: cols,
			act: func(m *model) tea.Cmd { return m.plain(ping) }})
	}
	return items
}

func isDevices(l *list.Model) bool {
	if l == nil || len(l.Items()) == 0 {
		return false
	}
	it, ok := l.Items()[0].(item)
	return ok && it.cols != nil
}

// setupDevices turns a list into the device table. The screen draws its own title and filter line.
func setupDevices(l *list.Model) {
	l.SetDelegate(deviceDelegate{})
	l.SetShowTitle(false)
	l.SetShowFilter(false)
	l.Filter = containsFilter
}

// sortDevices moves to the next sortable column, with the IP order for equal values.
func (m *model) sortDevices() tea.Cmd {
	l := m.cur()
	m.devSort = (m.devSort + 1) % sortableCols
	k := m.devSort
	items := slices.Clone(l.Items())
	slices.SortStableFunc(items, func(a, b list.Item) int {
		ca, cb := a.(item).cols, b.(item).cols
		byIP := netip.MustParseAddr(ca[0]).Compare(netip.MustParseAddr(cb[0])) // deviceItems keeps valid IPs only
		if k == 0 {
			return byIP
		}
		return cmp.Or(strings.Compare(sortKey(ca[k]), sortKey(cb[k])), byIP)
	})
	return l.SetItems(items)
}

// sortKey compares without case and puts unknown values ("", "?", only "(gateway)") last.
func sortKey(s string) string {
	if s == "" || s == "?" || strings.HasPrefix(s, "(") {
		return "~"
	}
	return strings.ToLower(s)
}

// containsFilter keeps the items that contain the text (any case), in the order of the list.
// The fuzzy default ranks the matches, and that would undo the sort.
func containsFilter(term string, targets []string) []list.Rank {
	t := strings.ToLower(term)
	var ranks []list.Rank
	for i, s := range targets {
		if strings.Contains(strings.ToLower(s), t) {
			ranks = append(ranks, list.Rank{Index: i})
		}
	}
	return ranks
}

// devicesView draws the title with the count (or the filter input), the column names and the rows.
func (m *model) devicesView() string {
	l, w := m.cur(), m.cw()
	top := l.FilterInput.View()
	if l.FilterState() != list.Filtering {
		count := fmt.Sprintf("%d devices", len(l.Items()))
		if l.FilterState() == list.FilterApplied {
			count = fmt.Sprintf("%d of %d · filter %q", len(l.VisibleItems()), len(l.Items()), l.FilterValue())
		}
		top = tint(cAccent).Bold(true).Render(l.Title) + "  " + tint(cMuted).Render(count)
	}
	return ansi.Truncate(top, w, "…") + "\n\n" + deviceLine(w, styledCells(w, m.devSort)) + "\n" + l.View()
}

// deviceWidths are the column widths for a row of width w. A narrow row drops the MAC;
// a wide one caps the name and the vendor, so the columns stay close together.
func deviceWidths(w int) []int {
	rest := w - 2 - 15 - 17 - 3*2
	mac := 17
	if rest < 30 {
		mac, rest = 0, rest+17+2
	}
	name := min(rest*2/5, 34)
	return []int{15, name, min(rest-name, 40), mac}
}

// cell cuts or pads s to w columns, then styles it.
func cell(s string, w int, st lipgloss.Style) string {
	t := ansi.Truncate(s, w, "…")
	return st.Render(t + strings.Repeat(" ", max(w-ansi.StringWidth(t), 0)))
}

// styledCells are the column names, the sorted one in the accent color with an arrow.
func styledCells(w, sorted int) []string {
	ws := deviceWidths(w)
	var cells []string
	for i, name := range deviceCols {
		st := tint(cMuted).Bold(true)
		if i == sorted {
			name, st = name+" ↑", tint(cAccent).Bold(true)
		}
		cells = append(cells, cell(name, ws[i], st))
	}
	return cells
}

// deviceLine joins the cells that fit: the MAC cell goes away on a narrow screen.
func deviceLine(w int, cells []string) string {
	if deviceWidths(w)[3] == 0 {
		cells = cells[:3]
	}
	return "  " + strings.Join(cells, "  ")
}

type deviceDelegate struct{}

func (deviceDelegate) Height() int { return 1 }

func (deviceDelegate) Spacing() int { return 0 }

func (deviceDelegate) Update(tea.Msg, *list.Model) tea.Cmd { return nil }

func (deviceDelegate) Render(w io.Writer, l list.Model, idx int, li list.Item) {
	it, ok := li.(item)
	if !ok {
		return
	}
	fmt.Fprint(w, deviceRow(it.cols, l.Width(), idx == l.Index()))
}

// deviceRow draws one device. Unknown values are a muted dash; this computer and the gateway use the accent color.
func deviceRow(c []string, width int, sel bool) string {
	on := func(s lipgloss.Style) lipgloss.Style {
		if sel {
			return s.Background(cSelBg)
		}
		return s
	}
	ws := deviceWidths(width)
	ip, name, vendor, mac := c[0], c[1], c[2], c[3]
	nameSt := on(tint(cText))
	switch {
	case name == "":
		name, nameSt = "—", on(tint(cMuted))
	case strings.Contains(name, "("):
		nameSt = on(tint(cAccent))
	}
	vendorSt := on(tint(cText))
	if vendor == "?" || strings.HasPrefix(vendor, "random MAC") {
		vendorSt = on(tint(cMuted))
		if vendor == "?" {
			vendor = "—"
		}
	}
	if sel {
		nameSt = nameSt.Bold(true)
	}
	gap := on(lipgloss.NewStyle()).Render("  ")
	cells := []string{cell(ip, ws[0], on(tint(cText))), cell(name, ws[1], nameSt), cell(vendor, ws[2], vendorSt)}
	if ws[3] > 0 {
		cells = append(cells, cell(mac, ws[3], on(tint(cMuted))))
	}
	if !sel {
		return gap + strings.Join(cells, gap)
	}
	lead := on(tint(cBar)).Render("▌") + on(lipgloss.NewStyle()).Render(" ")
	return lipgloss.NewStyle().Background(cSelBg).Width(width).Render(lead + strings.Join(cells, gap))
}
