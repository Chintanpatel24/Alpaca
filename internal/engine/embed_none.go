//go:build !embed

package engine

import "embed"

func embeddedEngineFS() (embed.FS, string, bool) {
	return embed.FS{}, "", false
}
