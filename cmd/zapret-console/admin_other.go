//go:build !windows

package main

func isAdmin() bool { return false }

func elevateQuery(args []string) int { return 1 }
