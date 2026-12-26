package download

import (
	"io"
	"time"
)

// FileStatus reports a file's preparation state. An empty status is an ordinary
// byte-count update. A staged file still needs publication by the caller.
type FileStatus string

const (
	FileStaged    FileStatus = "staged"
	FileComplete  FileStatus = "complete"
	FileFailed    FileStatus = "failed"
	FileTimedOut  FileStatus = "timeout"
	FileCancelled FileStatus = "cancelled"
	FileSkipped   FileStatus = "skipped"
)

type Progress struct {
	Stage             string
	Downloaded, Total int64
	BytesPerSecond    float64
	Detail            string
	FileStatus        FileStatus
}

// ProgressWriter tracks byte counts and rate without reading ahead.
type ProgressWriter struct {
	writer   io.Writer
	progress Progress
	report   func(Progress)
	offset   int64
	started  time.Time
	last     time.Time
	writeErr error
}

func NewProgressWriter(w io.Writer, started time.Time, initial Progress, report func(Progress)) *ProgressWriter {
	return &ProgressWriter{writer: w, progress: initial, report: report, offset: initial.Downloaded, started: started, last: started}
}

func (w *ProgressWriter) Write(p []byte) (int, error) {
	n, err := w.writer.Write(p)
	w.writeErr = err
	w.progress.Downloaded += int64(n)
	now := time.Now()
	if w.report != nil && now.Sub(w.last) >= 100*time.Millisecond {
		w.last = now
		w.progress.BytesPerSecond = float64(w.progress.Downloaded-w.offset) / now.Sub(w.started).Seconds()
		w.report(w.progress)
	}
	return n, err
}

// WriteError distinguishes a local writer failure from a response read error.
func (w *ProgressWriter) WriteError() error { return w.writeErr }
