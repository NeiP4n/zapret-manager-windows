//go:build ignore

// Validates the exact standalone release asset and writes only its SHA-256
// digest for the desktop build. No executable is copied into the embed tree.
package main

import (
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: pack-console-payload zmc.exe OUTPUT_DIRECTORY")
	}
	src, err := os.Open(args[0])
	if err != nil {
		return err
	}
	defer src.Close()
	const limit = 24 << 20
	data, err := io.ReadAll(io.LimitReader(src, limit+1))
	if err != nil {
		return err
	}
	if len(data) > limit {
		return fmt.Errorf("CLI asset exceeds 24 MiB")
	}
	exe, err := pe.NewFile(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer exe.Close()
	header, ok := exe.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || header.Subsystem != 3 || exe.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		return fmt.Errorf("CLI asset is not an x64 Windows console executable")
	}

	digest := filepath.Join(args[1], "ZapretConsole.sha256")
	out, err := os.OpenFile(digest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, writeErr := fmt.Fprintf(out, "%x\n", sha256.Sum256(data))
	closeErr := out.Close()
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(digest)
		if writeErr != nil {
			return writeErr
		}
		return closeErr
	}
	return nil
}
