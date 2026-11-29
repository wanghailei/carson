package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// landingLockFile is the repository's landing lock, in git's common folder: held via kernel flock only while one carson lands a task,
// so two landings never move main at once. Keeping the file in place (truncated to zero bytes on release rather than unlinked) keeps
// one stable inode for flock across concurrent callers.
const landingLockFile = "carson-land.lock"

// lockLanding takes the landing lock for task using a non-blocking kernel flock. If another carson holds the flock, the lock file is
// read to name the live landing. If a previous carson crashed (kernel released the flock, leaving its record behind) or a pre-flock
// carson wrote a record, the record's liveness is checked while holding the flock so stale records are cleared without racing.
func (r *repository) lockLanding(m Machine, task string) (release func(), note string, err error) {
	path := filepath.Join(r.common, landingLockFile)
	holder, _ := m.ownerRecord(task)
	holder.PID, holder.Started, holder.Created = m.PID, "", time.Now().UTC()
	if started, err := m.Processes.Started(m.PID); err == nil {
		holder.Started = started
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, "", refuse(failed, "the landing lock could not be taken (%v). Nothing was changed; run carson land %s again once that is cleared.", err, task)
	}
	unlock := func() {
		syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		file.Close()
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			if held, found, readErr := readRecordFile(path); readErr == nil && found {
				return nil, "", refuse(failed, "another landing is running in this repository — %s, by %s. Run carson land %s again when it has finished. Nothing was changed.", held.Task, ownerName(held), task)
			}
			return nil, "", refuse(failed, "another landing is running in this repository. Run carson land %s again when it has finished. Nothing was changed.", task)
		}
		return nil, "", refuse(failed, "the landing lock could not be taken (%v). Nothing was changed; run carson land %s again once that is cleared.", err, task)
	}
	existing, err := io.ReadAll(file)
	if err != nil {
		unlock()
		return nil, "", refuse(failed, "the landing lock is held, and cannot be read (%v). Nothing was changed; run carson land %s again once that is cleared.", err, task)
	}
	if len(bytes.TrimSpace(existing)) > 0 {
		var held Record
		if err := json.Unmarshal(existing, &held); err != nil {
			unlock()
			return nil, "", refuse(failed, "the landing lock is held, and cannot be read (%v). Nothing was changed; run carson land %s again once that is cleared.", err, task)
		}
		state, why := m.livenessOf(held)
		switch state {
		case live:
			unlock()
			return nil, "", refuse(failed, "another landing is running in this repository — %s, by %s. Run carson land %s again when it has finished. Nothing was changed.", held.Task, ownerName(held), task)
		case unknown:
			unlock()
			return nil, "", refuse(failed, "the landing lock is held by %s's landing, by %s, whose state is unknown (%s). Nothing was changed; run carson land %s again when that landing has finished, and if its session is gone, a person must settle it.", held.Task, ownerName(held), why, task)
		}
		note = "The landing lock left by an ended carson (" + held.Task + ", by " + ownerName(held) + ") is taken over."
	}
	data, err := json.MarshalIndent(holder, "", "\t")
	if err == nil {
		err = file.Truncate(0)
	}
	if err == nil {
		_, err = file.Seek(0, 0)
	}
	if err == nil {
		_, err = file.Write(append(data, '\n'))
	}
	if err != nil {
		unlock()
		return nil, "", refuse(failed, "the landing lock could not be written (%v). Nothing was changed; run carson land %s again once that is cleared.", err, task)
	}
	return func() {
		file.Truncate(0)
		unlock()
	}, note, nil
}
