package studio

import (
	"strings"
	"time"

	"github.com/xiejun23/Knooo/internal/sessions"
)

func updateScanFreshness(next *sessions.ScanReport, previous sessions.ScanReport, finished time.Time) {
	location := func(platform, distro string) [2]string {
		return [2]string{platform, strings.ToLower(distro)}
	}
	lastSuccess := make(map[[2]string]string, len(previous.Environments))
	for _, env := range previous.Environments {
		lastSuccess[location(env.Platform, env.WSL)] = env.LastSuccessfulScan
	}
	incomplete := map[[2]string]bool{}
	for _, root := range next.Roots {
		if root.State == "partial" || root.State == "unavailable" || root.State == "missing" && root.Configured {
			incomplete[location(root.Platform, root.WSL)] = true
		}
	}
	next.LastSuccessfulScan = previous.LastSuccessfulScan
	for i := range next.Environments {
		env := &next.Environments[i]
		key := location(env.Platform, env.WSL)
		env.LastSuccessfulScan = lastSuccess[key]
		if env.State == "scanned" && !incomplete[key] {
			env.LastSuccessfulScan = finished.UTC().Format(time.RFC3339Nano)
			next.LastSuccessfulScan = env.LastSuccessfulScan
		}
	}
}

func sameScanEnvironment(a, b sessions.Environment) bool {
	a.LastSuccessfulScan, b.LastSuccessfulScan = "", ""
	return a == b
}
