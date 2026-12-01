package app

import (
	"encoding/json"
	"os"
	"sync"
	"time"
)

// EventEntry is one entry of the panel's action journal (router 4.79: the events
// card on the dashboard shows the last actions of the panel; the journal
// keeps the newest 300).
type EventEntry struct {
	Ts   int64  `json:"ts"`
	Kind string `json:"kind"` // job | action | update | backup | system
	Text string `json:"text"`
}

const maxEvents = 300

var (
	evMu     sync.Mutex
	evLoaded bool
	evList   []EventEntry // oldest → newest
)

func eventsPath() string { return P("state", "events.json") }

func loadEventsLocked() {
	if evLoaded {
		return
	}
	evLoaded = true
	if b, err := os.ReadFile(eventsPath()); err == nil {
		_ = json.Unmarshal(b, &evList)
	}
	if len(evList) > maxEvents {
		evList = evList[len(evList)-maxEvents:]
	}
}

// Event appends an entry to the journal and persists it. It never fails the
// caller: a journal write error is not a reason to break the action itself.
func Event(kind, text string) {
	evMu.Lock()
	defer evMu.Unlock()
	loadEventsLocked()
	evList = append(evList, EventEntry{Ts: time.Now().Unix(), Kind: kind, Text: text})
	if len(evList) > maxEvents {
		evList = evList[len(evList)-maxEvents:]
	}
	b, err := json.Marshal(evList)
	if err != nil {
		return
	}
	_ = WriteFileAtomic(eventsPath(), b)
}

// Events returns up to n newest journal entries, newest first.
func Events(n int) []EventEntry {
	evMu.Lock()
	defer evMu.Unlock()
	loadEventsLocked()
	if n <= 0 || n > len(evList) {
		n = len(evList)
	}
	out := make([]EventEntry, 0, n)
	for i := len(evList) - 1; i >= 0 && len(out) < n; i-- {
		out = append(out, evList[i])
	}
	return out
}
