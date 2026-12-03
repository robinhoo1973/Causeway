package version

import (
	"fmt"
	"runtime/debug"
	"strings"
	"time"
)

// Version is the application release number. It can be overridden at build
// time with:
//
//	-X github.com/robinhoo1973/causeway/internal/version.Version=x.y.z
var Version = "0.4.1"

// Build is an optional build identifier. The default is derived from VCS
// metadata (YYYYMMDD-shortSHA); a binary built outside a repository shows dev.
var Build = ""

// BuildNumber returns the build identifier shown in the UI and CLI.
func BuildNumber() string {
	if build := strings.TrimSpace(Build); build != "" {
		return build
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		var revision, vcsTime string
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				revision = setting.Value
			case "vcs.time":
				vcsTime = setting.Value
			}
		}
		if revision != "" {
			short := revision
			if len(short) > 7 {
				short = short[:7]
			}
			date := time.Now().Format("20060102")
			if parsed, err := time.Parse(time.RFC3339, vcsTime); err == nil {
				date = parsed.Format("20060102")
			}
			return date + "-" + short
		}
	}
	return "dev"
}

// Label is the compact human-readable version/build label.
func Label() string {
	return fmt.Sprintf("v%s · build %s", Version, BuildNumber())
}
