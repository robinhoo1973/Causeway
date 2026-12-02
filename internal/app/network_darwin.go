//go:build darwin

package app

import (
	"bufio"
	"os/exec"
	"strings"
)

func defaultRoute() (string, string) {
	out, err := exec.Command("route", "-n", "get", "default").Output()
	if err != nil {
		return "", ""
	}
	gateway, iface := "", ""
	scanner := bufio.NewScanner(strings.NewReader(string(out)))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "gateway:") {
			gateway = strings.TrimSpace(strings.TrimPrefix(line, "gateway:"))
		}
		if strings.HasPrefix(line, "interface:") {
			iface = strings.TrimSpace(strings.TrimPrefix(line, "interface:"))
		}
	}
	return iface, gateway
}

func interfaceMAC(iface string) string {
	if iface == "" {
		return ""
	}
	out, err := exec.Command("ifconfig", iface).Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		for i := 0; i+1 < len(fields); i++ {
			if fields[i] == "ether" {
				return fields[i+1]
			}
		}
	}
	return ""
}
