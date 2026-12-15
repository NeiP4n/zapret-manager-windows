package main

// replaceTrayIcon keeps the old owned handle if loading or shell publication
// fails. A new selection is committed only after the native adapter accepts it.
// This contract is exercised with fake handles on any platform.
func replaceTrayIcon(current string, old uintptr, wanted string, load func(string) uintptr, publish func(uintptr) bool, destroy func(uintptr)) (string, uintptr, bool) {
	if wanted == "" || wanted == current {
		return current, old, false
	}
	h := load(wanted)
	if h == 0 {
		return current, old, false
	}
	if !publish(h) {
		destroy(h)
		return current, old, false
	}
	if old != 0 {
		destroy(old)
	}
	return wanted, h, true
}
