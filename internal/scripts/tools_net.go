package scripts

import (
	"fmt"
	"net/netip"

	"github.com/albertovincenzi/bignami/internal/shell"
)

// NetDevicesScript lists the devices on the local network, sorted by "ip" (the default), "name"
// or "vendor". With a filter it keeps the rows whose IP, MAC, name or vendor contain it (any case).
func NetDevicesScript(by, filter string) (string, error) {
	switch by {
	case "":
		by = "ip"
	case "ip", "name", "vendor":
	default:
		return "", fmt.Errorf("sort must be ip, name or vendor")
	}
	return netDevices("table", by, filter), nil
}

// NetDevicesRows prints one device per line in IP order: IP, MAC, name ("" when unknown), vendor, tab-separated.
var NetDevicesRows = netDevices("rows", "ip", "")

func netDevices(out, by, filter string) string {
	return "out=" + out + " by=" + by + " filter=" + shell.Quote(filter) + "\n" + netDevicesScript
}

// NetDeviceScript shows one device and pings it. The name comes from the network, so every value is quoted.
// The first line names the run in the TUI pane, so the IP must be a real address.
func NetDeviceScript(ip, mac, name, vendor string) (string, error) {
	if a, err := netip.ParseAddr(ip); err != nil || !a.Is4() { // an IPv6 zone may hold a newline
		return "", fmt.Errorf("not an IPv4 address: %q", ip)
	}
	return "# ping -c 3 " + ip + "\n" +
		"printf 'IP      %s\\nMAC     %s\\nName    %s\\nVendor  %s\\n\\n' " +
		shell.Quote(ip) + " " + shell.Quote(mac) + " " + shell.Quote(name) + " " + shell.Quote(vendor) +
		` && if [ "$(uname)" = Darwin ]; then t=-t; else t=-w; fi && ping -c 3 $t 5 ` + shell.Quote(ip) + " 2>&1", nil // many devices drop ping: stop after 5s
}

// netDevicesScript pings every address of the /24, then reads the neighbor (ARP) table.
// Names come from reverse DNS, else from mDNS (.local).
// The vendor comes from the MAC prefix and the IEEE list, kept in the cache for 90 days.
// shortcut: it pings only the /24 of this computer; on a larger subnet it shows only the devices
// already in the ARP table outside that /24. Sweep the real netmask if somebody needs it.
// shortcut: MA-L (24-bit) prefixes only; devices with MA-M/MA-S blocks show "IEEE Registration Authority".
const netDevicesScript = `set -u
os=$(uname)
if [ "$os" = Darwin ]; then
  ifc=$(route -n get default 2>/dev/null | awk '/interface:/{print $2}')
  gw=$(route -n get default 2>/dev/null | awk '/gateway:/{print $2}')
  me=$(ipconfig getifaddr "$ifc" 2>/dev/null)
  wait1='-t1'
else
  ifc=$(ip route show default 2>/dev/null | awk '{for (i = 1; i < NF; i++) if ($i == "dev") {print $(i+1); exit}}')
  gw=$(ip route show default 2>/dev/null | awk '{print $3; exit}')
  me=$(ip -4 -o addr show dev "$ifc" 2>/dev/null | awk '{split($4, a, "/"); print a[1]; exit}')
  wait1='-W1'
fi
if [ -z "$me" ]; then
  echo "no IPv4 address on the default route ($ifc): is the network on?" >&2
  exit 1
fi

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# every ping makes the system ask for the MAC (ARP), also when the device drops ping
net=${me%.*}
i=1
while [ "$i" -le 254 ]; do
  ping -c1 $wait1 "$net.$i" >/dev/null 2>&1 &
  i=$((i + 1))
done
wait

if [ "$os" = Darwin ]; then
  arp -an | awk -v i="$ifc" '$6 == i && $4 ~ /:/ {gsub(/[()]/, "", $2); print $2, $4}'
else
  ip -4 neigh show dev "$ifc" | awk '{for (k = 1; k < NF; k++) if ($k == "lladdr") print $1, $(k+1)}'
fi | sort -t . -k1,1n -k2,2n -k3,3n -k4,4n > "$tmp/neigh"

lookup() {
  if command -v dig >/dev/null 2>&1; then
    n=$(dig -x "$1" +short +time=1 +tries=1 2>/dev/null | grep -v '^;' | head -n1)
    [ -n "$n" ] || n=$(dig -x "$1" @224.0.0.251 -p 5353 +short +time=1 +tries=1 2>/dev/null | grep -v '^;' | head -n1)
  else
    n=$(getent hosts "$1" 2>/dev/null | awk '{print $2; exit}')
  fi
  [ -n "$n" ] && printf '%s %s\n' "$1" "${n%.}"
}
while read -r addr mac; do
  lookup "$addr" &
done < "$tmp/neigh" > "$tmp/names"
wait

oui=${XDG_CACHE_HOME:-$HOME/.cache}/bignami/oui.tsv
if [ ! -s "$oui" ] || [ -n "$(find "$oui" -mtime +90 2>/dev/null)" ]; then
  mkdir -p "${oui%/*}"
  curl -fsSL --max-time 40 https://standards-oui.ieee.org/oui/oui.txt 2>/dev/null |
    awk -F '\t' '/\(base 16\)/ {sub(/\r$/, ""); split($1, a, " "); print a[1] "\t" $3}' > "$oui.tmp"
  if [ -s "$oui.tmp" ]; then
    mv "$oui.tmp" "$oui"
  else
    rm -f "$oui.tmp"
    echo "could not download the vendor list from standards-oui.ieee.org" >&2
  fi
fi

# every row gets a sort key first; the filter goes through the environment, so awk never parses it
NET_FILTER=$filter awk -v by="$by" -v me="$me" -v gw="$gw" -v oui="$oui" -v names="$tmp/names" '
BEGIN {
  while ((getline l < oui) > 0) { split(l, a, "\t"); v[a[1]] = a[2] }
  while ((getline l < names) > 0) { split(l, a, " "); nm[a[1]] = a[2] }
  f = tolower(ENVIRON["NET_FILTER"])
}
{
  if (split($2, o, ":") != 6) next
  mac = ""
  for (k = 1; k <= 6; k++) mac = mac (k > 1 ? ":" : "") (length(o[k]) < 2 ? "0" : "") tolower(o[k])
  c = substr(mac, 2, 1)
  if (index("13579bdf", c)) next # multicast and broadcast
  ven = v[toupper(substr(mac, 1, 2) substr(mac, 4, 2) substr(mac, 7, 2))]
  if (ven == "" && index("26ae", c)) ven = "random MAC (private Wi-Fi address)"
  if (ven == "") ven = "?"
  raw = ($1 in nm) ? nm[$1] : ""
  gsub(/\\032/, " ", raw) # dig escapes a space in a name
  name = raw
  if ($1 == me) name = name " (this computer)"
  if ($1 == gw) name = name " (gateway)"
  sub(/^ /, "", name)
  if (f != "" && !index(tolower($1 " " mac " " name " " ven), f)) next
  key = "" # by ip: the rows are already in IP order and the sort is stable
  if (by == "name") key = (raw == "") ? "~" : raw # "~" puts the unknown ones last
  if (by == "vendor") key = (ven == "?") ? "~" : ven
  print key "\t" $1 "\t" mac "\t" name "\t" ven
}
' "$tmp/neigh" | LC_ALL=C sort -s -f -t "$(printf '\t')" -k1,1 | cut -f2- > "$tmp/rows"

if [ "$out" = rows ]; then
  cat "$tmp/rows"
  exit 0
fi
echo "Interface $ifc · this computer $me · gateway $gw"
echo
printf '%-15s  %-17s  %-34s  %s\n' IP MAC NAME VENDOR
awk -F '\t' '{printf "%-15s  %-17s  %-34s  %s\n", $1, $2, ($3 == "" ? "?" : $3), $4}' "$tmp/rows"
echo
n=$(wc -l < "$tmp/rows" | tr -d ' ')
if [ -n "$filter" ]; then
  printf '%s devices match "%s"\n' "$n" "$filter"
else
  echo "$n devices"
fi
`
