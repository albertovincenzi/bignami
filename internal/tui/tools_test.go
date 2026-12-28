package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestEveryDomainHasProductsWithCommands(t *testing.T) {
	want := map[string]bool{"AWS": true, "Kubernetes": true, "GitHub": true, "Helm": true, "Google Cloud": true, "Docker": true, "Network": true}
	for _, d := range domains {
		delete(want, d.name)
		if d.icon == "" || d.color == nil {
			t.Errorf("%s needs an icon and a color", d.name)
		}
	}
	if len(want) != 0 {
		t.Errorf("missing domains: %v", want)
	}
}

const sampleDevices = "10.0.0.1\t00:11:22:33:44:55\trouter.lan (gateway)\tAcme Corp\n" +
	"10.0.0.3\t00:11:22:aa:bb:cc\t\tAcme Corp\n" +
	"10.0.0.7\t6a:2e:45:3e:19:a4\tMy Phone.local\trandom MAC (private Wi-Fi address)\n" +
	"not-an-ip\t00:11:22:aa:bb:dd\t\tAcme Corp\n"

func TestDeviceTableSortsAndKeepsTheOrderWhenFiltered(t *testing.T) {
	m := newModel()
	m.w, m.h = 120, 40
	m.push("Devices", deviceItems(sampleDevices))
	if !isDevices(m.cur()) || len(m.cur().Items()) != 3 {
		t.Fatalf("the rows with a valid IP must make a device table: %d items", len(m.cur().Items()))
	}
	visible := func() string {
		var ips []string
		for _, it := range m.cur().VisibleItems() {
			ips = append(ips, it.(item).cols[0])
		}
		return strings.Join(ips, " ")
	}
	press := func(col int, want string) {
		t.Helper()
		if _, cmd := m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")}); cmd != nil {
			m.Update(cmd()) // a filtered list sends its new matches
		}
		if m.devSort != col || visible() != want {
			t.Errorf("sorted by %s: got %q, want %q", deviceCols[m.devSort], visible(), want)
		}
	}
	press(1, "10.0.0.7 10.0.0.1 10.0.0.3") // name: the unknown ones last
	press(2, "10.0.0.1 10.0.0.3 10.0.0.7") // vendor: the same vendor in IP order
	press(0, "10.0.0.1 10.0.0.3 10.0.0.7")

	m.cur().SetFilterText(":") // every row has a MAC
	press(1, "10.0.0.7 10.0.0.1 10.0.0.3")
	m.cur().SetFilterText("ACME")
	if got := visible(); got != "10.0.0.1 10.0.0.3" {
		t.Errorf("the filter must keep the rows that contain the text, any case: %q", got)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "2 of 3") || !strings.Contains(v, "NAME ↑") {
		t.Errorf("the table must show the filtered count and the sorted column:\n%s", v)
	}
}

func TestDeviceTableUsesTheWholeWidthAndThePaneReplacesIt(t *testing.T) {
	m := newModel()
	m.w, m.h = 140, 40
	m.push("LAN", netLocalItems())
	if !m.split() {
		t.Fatal("a wide window splits the usual lists and the pane")
	}
	m.push("Devices", deviceItems(sampleDevices))
	if m.split() || m.cur().Width() != m.cw() {
		t.Errorf("the device table must take the whole width: %d of %d", m.cur().Width(), m.cw())
	}
	m.capture(nil, "# ping -c 3 10.0.0.1\necho hi")
	defer m.stop()
	if !m.paneVisible() || !m.focusOut || m.run.title != "ping -c 3 10.0.0.1" {
		t.Errorf("a command on the table takes the screen and shows its short title: %v %v %q", m.paneVisible(), m.focusOut, m.run.title)
	}
	m.key(tea.KeyMsg{Type: tea.KeyEsc})
	if m.paneVisible() || !strings.Contains(ansi.Strip(m.View()), "VENDOR") {
		t.Error("esc must bring the table back")
	}
}
