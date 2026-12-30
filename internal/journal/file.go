package journal

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// File is the journal on disk: one JSON object per line. It is history: the work itself lives on disk and on GitHub.
type File struct{ Path string }

// Read gives every event, in order. Lines that are broken or of another shape are skipped, and no file is no events.
func (f File) Read() ([]Event, error) {
	raw, err := os.ReadFile(f.Path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var events []Event
	for line := range bytes.SplitSeq(raw, []byte("\n")) {
		if e, ok := parse(line); ok {
			events = append(events, e)
		}
	}
	return events, nil
}

// Append writes one more event. Only the owner of the computer can read the file.
func (f File) Append(e Event) (err error) {
	line, err := json.Marshal(e.Trimmed(), jsontext.AllowInvalidUTF8(true))
	if err != nil {
		return err
	}
	dir := filepath.Dir(f.Path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(f.Path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	if err := file.Chmod(0o600); err != nil {
		return err
	}
	cut, err := cutShort(file)
	if err != nil {
		return err
	}
	if cut {
		line = append([]byte("\n"), line...)
	}
	_, err = file.Write(append(line, '\n'))
	return err
}

// Whether a crash left the last line in half, which must not swallow the next one.
func cutShort(file *os.File) (bool, error) {
	info, err := file.Stat()
	if err != nil || info.Size() == 0 {
		return false, err
	}
	last := make([]byte, 1)
	if _, err := file.ReadAt(last, info.Size()-1); err != nil {
		return false, err
	}
	return last[0] != '\n', nil
}
