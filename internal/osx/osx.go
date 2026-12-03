// Package osx is the Windows system layer: hidden command execution, PowerShell, firewall,
// processes, elevation and the service. Non-Windows builds get a simulated layer so the panel
// can be developed and tested anywhere (ZM dev mode).
package osx

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// SvcStartType is a service's start type, platform-neutral (the mgr
// package's own type is Windows-only and cannot appear in shared code).
type SvcStartType int

const (
	StartTypeUnknown SvcStartType = iota
	StartTypeAutomatic
	StartTypeManual
	StartTypeDisabled
)

// Run executes a console program without a window and returns combined output.
func Run(ctx context.Context, timeout time.Duration, name string, args ...string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	c, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if app.Dev && !devAllowed(name) {
		app.Logf("[dev] run: %s %s", name, strings.Join(args, " "))
		return devRun(name, args), nil
	}
	cmd := exec.CommandContext(c, name, args...)
	hideWindow(cmd)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	out := strings.TrimSpace(strings.ReplaceAll(buf.String(), "\r", ""))
	if err != nil && c.Err() == context.DeadlineExceeded {
		return out, fmt.Errorf("%s: превышено время ожидания", name)
	}
	return out, err
}

// PS runs a PowerShell script with UTF-8 output (avoids cp866/cp1251 mojibake on Russian Windows).
func PS(ctx context.Context, timeout time.Duration, script string) (string, error) {
	full := "$ProgressPreference='SilentlyContinue';[Console]::OutputEncoding=[Text.Encoding]::UTF8;" + script
	if app.Dev {
		app.Logf("[dev] ps: %s", script)
		return devPS(script), nil
	}
	return Run(ctx, timeout, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive",
		"-ExecutionPolicy", "Bypass", "-Command", full)
}

// PSQuote quotes a string for a single-quoted PowerShell literal.
func PSQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// ---- Windows Defender exclusions ----
// The manager only ever adds its OWN data folder (app.Base) here: winws is a
// known false positive (error 225), and the user confirms the exclusion with a
// panel button. The antivirus itself is never disabled or reconfigured.

var devDefExcl = map[string]bool{}

// DefenderPathKey normalizes a path for comparison: case-insensitive, slashes
// unified, no trailing slash.
func DefenderPathKey(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, "/", `\`))
	return strings.ToLower(strings.TrimRight(p, `\`))
}

// DefenderAddScript is the PowerShell that adds one folder to the exclusions.
func DefenderAddScript(dir string) string {
	return "Add-MpPreference -ExclusionPath " + PSQuote(dir)
}

// DefenderListScript is the PowerShell that prints current exclusion paths, one per line.
func DefenderListScript() string { return "(Get-MpPreference).ExclusionPath" }

// ParseDefenderExclusions splits Get-MpPreference output into paths.
func ParseDefenderExclusions(out string) []string {
	var res []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			res = append(res, l)
		}
	}
	return res
}

// DefenderExcludes reports whether dir is in the exclusion list.
func DefenderExcludes(list []string, dir string) bool {
	k := DefenderPathKey(dir)
	for _, p := range list {
		if DefenderPathKey(p) == k {
			return true
		}
	}
	return false
}

// AddDefenderExclusion adds dir to the Windows Defender exclusion paths.
func AddDefenderExclusion(ctx context.Context, dir string) error {
	if app.Dev {
		devDefExcl[DefenderPathKey(dir)] = true
		return nil
	}
	_, err := PS(ctx, time.Minute, DefenderAddScript(dir))
	return err
}

// DefenderExclusions lists the current Windows Defender exclusion paths.
func DefenderExclusions(ctx context.Context) ([]string, error) {
	if app.Dev {
		var res []string
		for k := range devDefExcl {
			res = append(res, k)
		}
		return res, nil
	}
	out, err := PS(ctx, time.Minute, DefenderListScript())
	if err != nil {
		return nil, err
	}
	return ParseDefenderExclusions(out), nil
}

// ---- firewall (Windows Defender Firewall rules created by the manager carry a "ZM " prefix) ----

func FirewallRuleExists(name string) bool {
	if app.Dev {
		return devFW[name]
	}
	out, _ := PS(nil, 20*time.Second, "if(Get-NetFirewallRule -DisplayName "+PSQuote(name)+" -ErrorAction SilentlyContinue){'yes'}")
	return strings.Contains(out, "yes")
}

// FirewallBlock adds an outbound block rule: proto TCP/UDP, ports like "443" or "80,443".
func FirewallBlock(name, proto, ports string) error {
	if app.Dev {
		devFW[name] = true
		return nil
	}
	p := "@(" + quoteList(strings.Split(ports, ",")) + ")"
	_, err := PS(nil, 30*time.Second, fmt.Sprintf(
		"Remove-NetFirewallRule -DisplayName %s -ErrorAction SilentlyContinue; New-NetFirewallRule -DisplayName %s -Direction Outbound -Protocol %s -RemotePort %s -Action Block -Profile Any | Out-Null",
		PSQuote(name), PSQuote(name), proto, p))
	return err
}

// FirewallAllowInbound opens a listening port for LAN clients (TG proxy, etc.).
func FirewallAllowInbound(name, proto, port string) error {
	if app.Dev {
		devFW[name] = true
		return nil
	}
	_, err := PS(nil, 30*time.Second, fmt.Sprintf(
		"Remove-NetFirewallRule -DisplayName %s -ErrorAction SilentlyContinue; New-NetFirewallRule -DisplayName %s -Direction Inbound -Protocol %s -LocalPort %s -Action Allow -Profile Private,Domain | Out-Null",
		PSQuote(name), PSQuote(name), proto, port))
	return err
}

// FirewallAllowInboundAny is FirewallAllowInbound for ports deliberately
// opened to the internet (TG proxy «Из интернета»): the rule applies on every
// network profile, including Public.
func FirewallAllowInboundAny(name, proto, port string) error {
	if app.Dev {
		devFW[name] = true
		return nil
	}
	_, err := PS(nil, 30*time.Second, fmt.Sprintf(
		"Remove-NetFirewallRule -DisplayName %s -ErrorAction SilentlyContinue; New-NetFirewallRule -DisplayName %s -Direction Inbound -Protocol %s -LocalPort %s -Action Allow -Profile Any | Out-Null",
		PSQuote(name), PSQuote(name), proto, port))
	return err
}

func FirewallRemove(name string) {
	if app.Dev {
		delete(devFW, name)
		return
	}
	_, _ = PS(nil, 30*time.Second, "Remove-NetFirewallRule -DisplayName "+PSQuote(name)+" -ErrorAction SilentlyContinue")
}

func quoteList(xs []string) string {
	var q []string
	for _, x := range xs {
		if x = strings.TrimSpace(x); x != "" {
			q = append(q, PSQuote(x))
		}
	}
	return strings.Join(q, ",")
}

var devFW = map[string]bool{}

// FlushDNS clears the Windows resolver cache after hosts / DNS changes (router: dnsmasq restart).
func FlushDNS() { _, _ = Run(nil, 15*time.Second, "ipconfig", "/flushdns") }
