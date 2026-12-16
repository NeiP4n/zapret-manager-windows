package app

import (
	"encoding/json"
	"os"
	"sync"
)

// jobRecord is one journal entry: the compact trace of a job that survives
// a service restart (state/jobs.json). Lines keeps only the tail — the
// full log is mirrored to manager.log by Job.Say anyway.
type jobRecord struct {
	Name   string   `json:"name"`
	Label  string   `json:"label"`
	Start  int64    `json:"start"`
	Finish int64    `json:"finish"` // 0 = never finished (interrupted)
	Failed bool     `json:"failed"`
	Error  string   `json:"error,omitempty"`
	Lines  []string `json:"lines,omitempty"`
}

const (
	jobJournalMax   = 20
	jobJournalLines = 50
)

var (
	journalMu     sync.Mutex
	journalCache  []jobRecord
	journalLoaded bool
)

func journalPath() string { return P("state", "jobs.json") }

func loadJournal() []jobRecord {
	if journalLoaded {
		return journalCache
	}
	journalLoaded = true
	journalCache = nil
	if b, err := os.ReadFile(journalPath()); err == nil {
		_ = json.Unmarshal(b, &journalCache)
	}
	return journalCache
}

// journalUpsert replaces (or appends) the record for a job name, trims the
// journal to the most recent entries and persists it atomically — a crash
// mid-write never leaves a torn JSON behind.
func journalUpsert(rec jobRecord) {
	journalMu.Lock()
	defer journalMu.Unlock()
	recs := loadJournal()
	out := recs[:0]
	for _, r := range recs {
		if r.Name != rec.Name {
			out = append(out, r)
		}
	}
	out = append(out, rec)
	if len(out) > jobJournalMax {
		out = out[len(out)-jobJournalMax:]
	}
	journalCache = out
	if b, err := json.Marshal(out); err == nil {
		_ = WriteFileAtomic(journalPath(), b)
	}
}

func journalGet(name string) (jobRecord, bool) {
	journalMu.Lock()
	defer journalMu.Unlock()
	for _, r := range loadJournal() {
		if r.Name == name {
			return r, true
		}
	}
	return jobRecord{}, false
}

// journalRecord builds the record for a job in its current state; called
// with j.mu held.
func (j *Job) journalRecord(finish int64) jobRecord {
	lines := j.lines
	if len(lines) > jobJournalLines {
		lines = lines[len(lines)-jobJournalLines:]
	}
	return jobRecord{
		Name:   j.Name,
		Label:  j.Label,
		Start:  j.started.Unix(),
		Finish: finish,
		Failed: j.failed,
		Error:  j.errText,
		Lines:  append([]string(nil), lines...),
	}
}

// journalStart records a job start (Finish = 0 until it completes).
func (j *Job) journalStart() {
	j.mu.Lock()
	rec := j.journalRecord(0)
	j.mu.Unlock()
	journalUpsert(rec)
}

// journalFinish records a job completion. Only the once-winner of finish()
// calls it, so the journal never sees a double finish.
func (j *Job) journalFinish() {
	j.mu.Lock()
	rec := j.journalRecord(j.ended.Unix())
	j.mu.Unlock()
	journalUpsert(rec)
}

// journalStatus answers JobState from the journal when the job is not in
// memory (the service restarted since). A record without a finish is an
// interrupted job: failed, with the honest explanation.
func journalStatus(name string) (JobStatus, bool) {
	rec, ok := journalGet(name)
	if !ok {
		return JobStatus{}, false
	}
	st := JobStatus{Name: rec.Name, Label: rec.Label, Exists: true, Started: rec.Start, Ended: rec.Finish, LogLines: len(rec.Lines)}
	if rec.Finish > 0 {
		st.Failed = rec.Failed
		st.Error = rec.Error
		st.Elapsed = rec.Finish - rec.Start
	} else {
		st.Failed = true
		st.Interrupted = true
		st.Error = "прервано перезапуском службы"
		st.Elapsed = 0 // duration unknown — not invented
	}
	return st, true
}

// journalLines serves JobLog for a job that lives only in the journal.
func journalLines(name string, from int) ([]string, bool) {
	rec, ok := journalGet(name)
	if !ok {
		return nil, false
	}
	if from < 0 {
		from = 0
	}
	if from >= len(rec.Lines) {
		return nil, true
	}
	return append([]string(nil), rec.Lines[from:]...), true
}
