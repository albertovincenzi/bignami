package scripts

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// netCommon are the fake commands of both systems: the script never touches the real network.
var netCommon = map[string]string{
	"ping": "exit 0",
	"dig": `case "$*" in
  "-x 10.0.0.1 +short"*) echo router.lan. ;;
  "-x 10.0.0.7 @224.0.0.251"*) printf '%s\n' 'My\032Phone.local.' ;;
esac`,
	"curl": `printf '001122     (base 16)\t\tAcme Corp\r\n'`,
}

var netSystems = map[string]map[string]string{
	"macOS": {
		"uname":    "echo Darwin",
		"route":    `printf '    gateway: 10.0.0.1\n  interface: en9\n'`,
		"ipconfig": "echo 10.0.0.5",
		"arp": `cat <<'EOF'
? (10.0.0.7) at 6a:2e:45:3e:19:a4 on en9 ifscope [ethernet]
? (10.0.0.1) at 0:11:22:33:44:55 on en9 ifscope [ethernet]
? (10.0.0.3) at 0:11:22:aa:bb:cc on en9 ifscope [ethernet]
? (10.0.0.9) at (incomplete) on en9 ifscope [ethernet]
? (10.0.0.255) at ff:ff:ff:ff:ff:ff on en9 ifscope [ethernet]
? (224.0.0.251) at 1:0:5e:0:0:fb on en9 ifscope permanent [ethernet]
? (192.168.9.9) at 0:11:22:33:44:66 on en0 ifscope [ethernet]
EOF`,
	},
	"Linux": {
		"uname": "echo Linux",
		"ip": `case "$*" in
  "route show default") echo "default via 10.0.0.1 dev eth9 proto dhcp metric 100" ;;
  "-4 -o addr show dev eth9") echo "2: eth9    inet 10.0.0.5/24 brd 10.0.0.255 scope global eth9" ;;
  "-4 neigh show dev eth9") printf '10.0.0.7 lladdr 6a:2e:45:3e:19:a4 STALE\n10.0.0.1 lladdr 00:11:22:33:44:55 REACHABLE\n10.0.0.3 lladdr 00:11:22:aa:bb:cc STALE\n10.0.0.9 FAILED\n' ;;
esac`,
	},
}

// runNet runs a script with the fake commands of one system first in PATH.
func runNet(t *testing.T, system, script string) string {
	t.Helper()
	cmds := maps.Clone(netCommon)
	maps.Copy(cmds, netSystems[system])
	dir := t.TempDir()
	for name, body := range cmds {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("sh", "-c", script)
	cmd.Env = []string{"PATH=" + dir + ":/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + t.TempDir()}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return string(out)
}

func netScript(t *testing.T, by, filter string) string {
	t.Helper()
	s, err := NetDevicesScript(by, filter)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// inOrder checks that every text appears after the one before it.
func inOrder(t *testing.T, out string, texts ...string) {
	t.Helper()
	last := -1
	for _, s := range texts {
		i := strings.Index(out, s)
		if i <= last {
			t.Errorf("%q is missing or out of order\n%s", s, out)
			return
		}
		last = i
	}
}

func TestNetDevicesTable(t *testing.T) {
	for system := range netSystems {
		t.Run(system, func(t *testing.T) {
			out := runNet(t, system, netScript(t, "", ""))
			for _, want := range []string{
				"gateway 10.0.0.1",
				"10.0.0.1         00:11:22:33:44:55  router.lan (gateway)",
				"10.0.0.3         00:11:22:aa:bb:cc  ?",
				"10.0.0.7         6a:2e:45:3e:19:a4  My Phone.local",
				"random MAC",
				"3 devices",
			} {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q in\n%s", want, out)
				}
			}
			for _, not := range []string{"10.0.0.9", "ff:ff", "224.0.0.251", "192.168.9.9"} {
				if strings.Contains(out, not) {
					t.Errorf("%q must not be listed\n%s", not, out)
				}
			}
			inOrder(t, out, "10.0.0.1 ", "10.0.0.3 ", "10.0.0.7 ")
		})
	}
}

func TestNetDevicesSortFilterAndRows(t *testing.T) {
	inOrder(t, runNet(t, "macOS", netScript(t, "name", "")), "10.0.0.7 ", "10.0.0.1 ", "10.0.0.3 ")   // unknown names last
	inOrder(t, runNet(t, "macOS", netScript(t, "vendor", "")), "10.0.0.1 ", "10.0.0.3 ", "10.0.0.7 ") // same vendor: IP order

	out := runNet(t, "macOS", netScript(t, "ip", "ACME"))
	if !strings.Contains(out, "10.0.0.1 ") || !strings.Contains(out, "10.0.0.3 ") || strings.Contains(out, "10.0.0.7 ") ||
		!strings.Contains(out, `2 devices match "ACME"`) {
		t.Errorf("the filter must keep the Acme devices only, any case\n%s", out)
	}

	want := "10.0.0.1\t00:11:22:33:44:55\trouter.lan (gateway)\tAcme Corp\n" +
		"10.0.0.3\t00:11:22:aa:bb:cc\t\tAcme Corp\n" +
		"10.0.0.7\t6a:2e:45:3e:19:a4\tMy Phone.local\trandom MAC (private Wi-Fi address)\n"
	if got := runNet(t, "macOS", NetDevicesRows); got != want {
		t.Errorf("rows:\n%q\nwant\n%q", got, want)
	}

	if _, err := NetDevicesScript("mac", ""); err == nil {
		t.Error("an unknown sort must fail")
	}
}

func TestNetScriptsNeverRunInput(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "pwned")
	for _, v := range []string{`it's`, "fe80::1%x\ntouch " + marker, "x; touch " + marker, "$(touch " + marker + ")", "`touch " + marker + "`", "x\ntouch " + marker} {
		runNet(t, "macOS", netScript(t, "ip", v))
		ping, err := NetDeviceScript("10.0.0.1", "00:11:22:33:44:55", v, v)
		if err != nil {
			t.Fatal(err)
		}
		if out := runNet(t, "macOS", ping); !strings.Contains(out, "Name    "+v) {
			t.Errorf("the device details must print the name as it is: %q\n%s", v, out)
		}
		if _, err := NetDeviceScript(v, "", "", ""); err == nil {
			t.Errorf("the IP %q must be refused: it goes into the title line", v)
		}
		if _, err := os.Stat(marker); err == nil {
			t.Fatalf("a script ran the input %q", v)
		}
	}
}
