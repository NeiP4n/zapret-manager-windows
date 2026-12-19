package osx

// NetworkApp describes a user-session application with an open network socket.
// Windows exposes UDP local sockets without remote endpoints.
type NetworkApp struct {
	Name      string
	Path      string
	Addresses []string
	UDP       bool
	TCPRTT    map[string]int // Recent Windows TCP RTT in ms, keyed by observed peer.
}
