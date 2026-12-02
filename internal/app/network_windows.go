//go:build windows

package app

import (
	"os/exec"
	"strings"
)

func defaultRoute() (string, string) {
	out, err := exec.Command("route", "print", "-4").Output()
	if err != nil {
		return "", ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 5 && fields[0] == "0.0.0.0" && fields[1] == "0.0.0.0" {
			// Destination, mask, gateway, interface, metric
			return fields[3], fields[2]
		}
	}
	return "", ""
}

func interfaceMAC(iface string) string {
	_ = iface
	out, err := exec.Command("getmac", "/fo", "csv", "/nh").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Split(line, ",")
		if len(fields) == 0 {
			continue
		}
		mac := strings.Trim(strings.TrimSpace(fields[0]), `"`)
		if strings.Count(mac, "-") == 5 {
			return strings.ToLower(mac)
		}
	}
	return ""
}
