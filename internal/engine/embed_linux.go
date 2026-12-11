//go:build embed && linux

package engine

import "embed"

//go:embed all:assets/linux
var engineFS embed.FS

func embeddedEngineFS() (embed.FS, string, bool) {
	return engineFS, "assets/linux", true
}
