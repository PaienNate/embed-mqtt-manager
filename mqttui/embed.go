package mqttui

import "embed"

// distFS holds the built frontend (mqttui/web/dist). Embedding it lets the UI be
// served without any external files on disk, matching redisui.
//
//go:embed all:web/dist
var distFS embed.FS
