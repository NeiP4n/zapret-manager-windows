//go:build !windows

package osx

type SecurityInfo struct {
	Admin    bool     `json:"admin"`
	Products []string `json:"products"`
	Error    string   `json:"error,omitempty"`
}

func ReadSecurityInfo() SecurityInfo { return SecurityInfo{Error: "Доступно в Windows"} }
