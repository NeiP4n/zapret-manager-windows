package web

import (
	"embed"
	"fmt"
)

//go:embed architecture_sources/*.txt
var architectureSources embed.FS

// Only these build-time source files are available to the panel.
var architectureSourceIDs = map[string]string{
	"server":   "internal/web/server.go",
	"core":     "internal/core/core.go",
	"status":   "internal/web/api.go",
	"rules":    "internal/routing/ops.go",
	"dns":      "internal/doh/doh.go",
	"zapret2":  "internal/zapret/zapret2.go",
	"video":    "internal/byetube/byetube.go",
	"telegram": "internal/tg/tg.go",
	"awg":      "internal/awg/awg.go",
	"overlay":  "internal/routing/overlay_ping.go",
	"monitor":  "internal/monitor/monitor.go",
	"strategy": "internal/zapret/strategy.go",
	"body":     "internal/zapret/body.go",
	"zapret":   "internal/zapret/zapret.go",
	"scope":    "internal/zapret/scope.go",
	"routing":  "internal/routing/engine.go",
	"vpn":      "internal/routing/vpn.go",
	"process":  "internal/osx/proc.go",
	"tester":   "internal/zapret/tester.go",
}

func architectureSource(id string) (any, error) {
	name, ok := architectureSourceIDs[id]
	if !ok {
		return nil, fmt.Errorf("неизвестный файл исходного кода")
	}
	b, err := architectureSources.ReadFile("architecture_sources/" + id + ".txt")
	if err != nil {
		return nil, err
	}
	return M{"path": name, "code": string(b)}, nil
}
