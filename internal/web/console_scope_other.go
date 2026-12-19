//go:build !windows

package web

func userConsolePathOps() consolePathOps { return consolePathOps{} }
