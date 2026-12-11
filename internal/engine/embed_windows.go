//go:build embed && windows

package engine

import "embed"

//go:embed all:assets/windows
var engineFS embed.FS

func embeddedEngineFS() (embed.FS, string, bool) {
	return engineFS, "assets/windows", true
}
