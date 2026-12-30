// This file embeds the backend-only plugin manifest and manifest resources.

package democontrolplugin

import "embed"

// EmbeddedFiles contains the plugin manifest and manifest resources.
//
//go:embed plugin.yaml manifest
var EmbeddedFiles embed.FS
