package osx

import "strings"

// SplitBinPath splits a service BinaryPathName into the exe path and its
// arguments. The stored form is EscapeArg(exe) + " " + args: the exe part
// is quoted only when it contains spaces, so a raw string comparison
// against the bare exe path can never work — parse it instead.
func SplitBinPath(s string) (exe string, args []string) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	if s[0] == '"' {
		if end := strings.Index(s[1:], `"`); end >= 0 {
			rest := strings.TrimSpace(s[end+2:])
			if rest != "" {
				args = strings.Fields(rest)
			}
			return s[1 : end+1], args
		}
	}
	if i := strings.IndexByte(s, ' '); i >= 0 {
		return s[:i], strings.Fields(s[i+1:])
	}
	return s, nil
}
