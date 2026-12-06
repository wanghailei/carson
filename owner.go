package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Record is who owns a task's worktree: a harness session, known by its process and that process's start time. It lives in git's
// administrative folder for the worktree, so it goes when the worktree goes and never shows in anyone's files. The landing lock is a
// record too, naming the carson that holds it.
type Record struct {
	Task    string `json:"task"`
	Harness string `json:"harness"`
	Session string `json:"session"`
	// Host is the Claude app's own id for the conversation the session belongs to, when the app runs it: the app makes a task's worktree
	// under that id, before the conversation's session exists, and the conversation then runs under an id of its own.
	Host     string    `json:"host,omitempty"`
	PID      int       `json:"pid"`
	Started  string    `json:"process_started"`
	Created  time.Time `json:"created"`
	Previous []Record  `json:"previous,omitempty"`
	Landed   string    `json:"landed,omitempty"`
}

const ownerFile = "carson-owner.json"

// errOwned is a record file that already exists: another session recorded it first.
var errOwned = errors.New("the record already exists")

// readOwner reads the owner record in a worktree's administrative folder. found is false when the worktree has none: it was made
// outside carson.
func readOwner(admin string) (Record, bool, error) {
	return readRecordFile(filepath.Join(admin, ownerFile))
}

// createOwner writes a new owner record where there is none; of two sessions recording the same worktree, exactly one succeeds.
func createOwner(admin string, record Record) error {
	return createRecordFile(filepath.Join(admin, ownerFile), record)
}

// replaceOwner replaces a worktree's owner record, judged ended, with record, for an adoption. An exclusive kernel flock on the
// administrative folder serialises concurrent adopters, and the replacement is renamed atomically over the existing record so
// carson-owner.json never disappears while another process reads it. Of two sessions adopting the same task, exactly one succeeds and
// the other gets errOwned.
func replaceOwner(admin string, judged, record Record) error {
	dir, err := os.Open(admin)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(dir.Fd()), syscall.LOCK_UN)
	path := filepath.Join(admin, ownerFile)
	current, found, err := readRecordFile(path)
	if err != nil {
		return err
	}
	if !found || !sameRecord(current, judged) {
		return errOwned
	}
	return writeRecordFile(path, record)
}

// sameRecord is whether two records are one: the same session's process, recorded at the same moment.
func sameRecord(a, b Record) bool {
	return a.Session == b.Session && a.PID == b.PID && a.Started == b.Started && a.Created.Equal(b.Created)
}

// writeOwner replaces a worktree's owner record.
func writeOwner(admin string, record Record) error {
	return writeRecordFile(filepath.Join(admin, ownerFile), record)
}

func readRecordFile(path string) (Record, bool, error) {
	var record Record
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return Record{}, false, nil
	}
	if err := json.Unmarshal(data, &record); err != nil {
		return Record{}, false, fmt.Errorf("%s cannot be read: %w", path, err)
	}
	return record, true, nil
}

// writeAside writes the record beside path into a freshly created unique temporary file, so no existing file or symlink is written
// through and concurrent writers never collide on a name.
func writeAside(path string, record Record) (string, error) {
	data, err := json.MarshalIndent(record, "", "\t")
	if err != nil {
		return "", err
	}
	aside, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.new")
	if err != nil {
		return "", err
	}
	_, err = aside.Write(append(data, '\n'))
	if err == nil {
		err = aside.Chmod(0o644)
	}
	if closed := aside.Close(); err == nil {
		err = closed
	}
	if err != nil {
		os.Remove(aside.Name())
		return "", err
	}
	return aside.Name(), nil
}

// writeRecordFile writes the record in one step — written aside, then renamed into place — so a crash never leaves half a record,
// and cleans up the temporary file if the rename fails.
func writeRecordFile(path string, record Record) error {
	aside, err := writeAside(path, record)
	if err != nil {
		return err
	}
	if err := os.Rename(aside, path); err != nil {
		os.Remove(aside)
		return err
	}
	return nil
}

// createRecordFile writes the record only where none is, linking it into place in one step that cannot overwrite: of two writers,
// exactly one succeeds and the other gets errOwned.
func createRecordFile(path string, record Record) error {
	aside, err := writeAside(path, record)
	if err != nil {
		return err
	}
	defer os.Remove(aside)
	if err := os.Link(aside, path); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return errOwned
		}
		return err
	}
	return nil
}
