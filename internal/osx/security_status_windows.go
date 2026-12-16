//go:build windows

package osx

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

type SecurityInfo struct {
	Admin    bool     `json:"admin"`
	Products []string `json:"products"`
	Error    string   `json:"error,omitempty"`
}

var securityCache struct {
	sync.Mutex
	at   time.Time
	info SecurityInfo
}

func ReadSecurityInfo() SecurityInfo {
	securityCache.Lock()
	defer securityCache.Unlock()
	if time.Since(securityCache.at) < 2*time.Minute {
		return securityCache.info
	}
	info := SecurityInfo{Admin: IsAdmin(), Products: []string{}}
	out, err := PS(context.Background(), 8*time.Second, `$ErrorActionPreference='Stop'; $p=@(Get-CimInstance -Namespace root/SecurityCenter2 -ClassName AntiVirusProduct | ForEach-Object {$_.displayName}); ConvertTo-Json -InputObject $p -Compress`)
	if err != nil {
		info.Error = "Центр безопасности Windows недоступен"
	} else if err = json.Unmarshal([]byte(strings.TrimSpace(out)), &info.Products); err != nil {
		info.Error = fmt.Sprintf("Не удалось прочитать список: %v", err)
	}
	securityCache.info = info
	securityCache.at = time.Now()
	return info
}
