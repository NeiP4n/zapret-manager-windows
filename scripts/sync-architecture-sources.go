// Refresh the explicitly allowlisted source snapshots before packaging.
package main

import (
	"fmt"
	"os"
	"regexp"
)

func main() {
	manifest, err := os.ReadFile("internal/web/architecture_source.go")
	if err != nil {
		panic(err)
	}
	entries := regexp.MustCompile(`(?m)^\s*"([a-z0-9]+)":\s*"(internal/[a-zA-Z0-9_/]+\.go)",`).FindAllStringSubmatch(string(manifest), -1)
	if len(entries) == 0 {
		panic("empty source allowlist")
	}
	for _, entry := range entries {
		data, err := os.ReadFile(entry[2])
		if err != nil {
			panic(err)
		}
		if err := os.WriteFile("internal/web/architecture_sources/"+entry[1]+".txt", data, 0644); err != nil {
			panic(err)
		}
	}
	fmt.Printf("Updated %d source snapshots\n", len(entries))
}
