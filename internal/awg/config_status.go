package awg

import (
	"encoding/base64"
	"strings"
)

// tunnelConfigError checks basic file integrity, not whether the client can
// connect. Addresses, endpoints and AWG options may legitimately be absent.
func tunnelConfigError(conf string) string {
	const malformed = "Некорректная конфигурация туннеля: проверьте секции и ключи"
	var section string
	var hasInterface, privateKey, peerKey bool
	peers := 0
	for _, line := range strings.Split(strings.TrimPrefix(conf, "\uFEFF"), "\n") {
		line = strings.TrimSpace(strings.SplitN(line, "#", 2)[0])
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			if section == "peer" && !peerKey {
				return malformed
			}
			switch strings.ToLower(line) {
			case "[interface]":
				if hasInterface || peers != 0 {
					return malformed
				}
				hasInterface = true
				section = "interface"
			case "[peer]":
				if !hasInterface {
					return malformed
				}
				peers++
				peerKey = false
				section = "peer"
			default:
				return malformed
			}
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if !ok || section == "" || strings.TrimSpace(name) == "" {
			return malformed
		}
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "privatekey":
			if section != "interface" || privateKey || !wireguardKeyFormat(value) {
				return malformed
			}
			privateKey = true
		case "publickey":
			if section != "peer" || peerKey || !wireguardKeyFormat(value) {
				return malformed
			}
			peerKey = true
		}
	}
	if !hasInterface || !privateKey || peers == 0 || !peerKey {
		return malformed
	}
	return ""
}

func wireguardKeyFormat(value string) bool {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	return err == nil && len(key) == 32
}
