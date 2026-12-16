//go:build !windows

package osx

import "fmt"

func OpenDataFolder() error { return fmt.Errorf("доступно в Windows") }
