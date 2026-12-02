//go:build linux

package app

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func defaultRoute() (string, string) {
	data, err := os.ReadFile("/proc/net/route")
	if err != nil {
		return "", ""
	}
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	scanner.Scan()
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 4 || fields[1] != "00000000" {
			continue
		}
		return fields[0], parseHexIPv4(fields[2])
	}
	return "", ""
}

func interfaceMAC(iface string) string {
	if iface == "" {
		return ""
	}
	if data, err := os.ReadFile(filepath.Join("/sys/class/net", iface, "address")); err == nil {
		return strings.TrimSpace(string(data))
	}
	return ""
}

func parseHexIPv4(value string) string {
	if len(value) != 8 {
		return ""
	}
	var octets [4]int
	for i := 0; i < 4; i++ {
		var octet int
		_, err := fmt.Sscanf(value[i*2:i*2+2], "%02x", &octet)
		if err != nil {
			return ""
		}
		octets[3-i] = octet
	}
	return fmt.Sprintf("%d.%d.%d.%d", octets[0], octets[1], octets[2], octets[3])
}
