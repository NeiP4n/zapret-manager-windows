//go:build !windows

package app

func appearanceReparsePoint(string) (bool, error) { return false, nil }
