package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/albertovincenzi/bignami/internal/scripts"
	"github.com/albertovincenzi/bignami/internal/shell"
)

var netLocalProduct = product{name: "LAN", desc: "devices: IP, MAC, name, vendor", icon: "⇄", color: cNet, items: netLocalItems}

// deviceSorts are the orders that the s key cycles on the device list. item.sortKeys follows this order.
var deviceSorts = []string{"IP", "name", "vendor"}

const devicesTitle = "Devices · by "

func netLocalItems() []list.Item {
	a := cmdItem("⇄", cNet)
	table, _ := scripts.NetDevicesScript("ip", "") // a fixed, valid sort: no error
	return []list.Item{
		a("Devices", "s sorts, / filters, enter pings (the scan takes a few seconds)", func(m *model) tea.Cmd { return m.devices() }),
		a("Devices as text", "the whole table in the output pane, to copy", doPlain(table)),
	}
}

func (m *model) devices() tea.Cmd {
	env := m.toolEnv()
	return m.load(devicesTitle+deviceSorts[0], func() ([]list.Item, error) {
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
	for i, ln := range strings.Split(strings.TrimSpace(rows), "\n") {
		f := strings.Split(ln, "\t")
		if len(f) != 4 {
			continue
		}
		ip, mac, name, vendor := f[0], f[1], f[2], f[3]
		title := strings.TrimSpace(ip + "  " + name)
		items = append(items, item{title: title, desc: vendor + " · " + mac, icon: "⇄", color: cNet,
			sortKeys: []string{fmt.Sprintf("%05d", i), sortKey(name), sortKey(vendor)},
			act:      func(m *model) tea.Cmd { return m.plain(scripts.NetDeviceScript(ip, mac, name, vendor)) }})
	}
	return items
}

// sortKey compares without case and puts unknown values ("", "?", only "(gateway)") last.
func sortKey(s string) string {
	if s == "" || s == "?" || strings.HasPrefix(s, "(") {
		return "~"
	}
	return strings.ToLower(s)
}

// sortDevices gives the device list its next order, with the IP order for equal keys.
// It reports false on any other list.
func sortDevices(l *list.Model) (tea.Cmd, bool) {
	base, cur, found := strings.Cut(l.Title, devicesTitle)
	if !found {
		return nil, false
	}
	k := (slices.Index(deviceSorts, cur) + 1) % len(deviceSorts)
	items := slices.Clone(l.Items())
	slices.SortStableFunc(items, func(a, b list.Item) int {
		ka, kb := a.(item).sortKeys, b.(item).sortKeys
		return cmp.Or(strings.Compare(ka[k], kb[k]), strings.Compare(ka[0], kb[0]))
	})
	l.Title = base + devicesTitle + deviceSorts[k]
	return l.SetItems(items), true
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
