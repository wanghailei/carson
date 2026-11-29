package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// landingLockFile holds the JSON record of the landing in progress, and landingFlockFile is the persistent zero-byte inode serialising
// landings via kernel flock. Keeping the flock inode in place while writing and removing landingLockFile inside the flock critical
// section gives race-free mutual exclusion without leaving an empty JSON file behind on release.
const (
	landingLockFile  = "carson-land.lock"
	landingFlockFile = "carson-land.flock"
)

// lockLanding takes the landing lock for task using a non-blocking kernel flock on landingFlockFile. If another carson holds the flock,
// landingLockFile is read to name the live landing. Once the flock is held, any existing landingLockFile (left by a crashed carson or a
// pre-flock carson) is inspected before replacing it, and release removes landingLockFile before releasing the flock.
func (r *repository) lockLanding(m Machine, task string) (release func(), note string, err error) {
	lockPath := filepath.Join(r.common, landingLockFile)
	flockPath := filepath.Join(r.common, landingFlockFile)
	holder, _ := m.ownerRecord(task)
	holder.PID, holder.Started, holder.Created = m.PID, "", time.Now().UTC()
	if started, err := m.Processes.Started(m.PID); err == nil {
		holder.Started = started
	}
	flockFile, err := os.OpenFile(flockPath, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, "", refuse(failed, "the landing lock could not be taken (%v). Nothing was changed; run carson land %s again once that is cleared.", err, task)
	}
	unlock := func() {
		syscall.Flock(int(flockFile.Fd()), syscall.LOCK_UN)
		flockFile.Close()
	}
	if err := syscall.Flock(int(flockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		flockFile.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			if held, found, readErr := readRecordFile(lockPath); readErr == nil && found {
				return nil, "", refuse(failed, "another landing is running in this repository — %s, by %s. Run carson land %s again when it has finished. Nothing was changed.", held.Task, ownerName(held), task)
			}
			return nil, "", refuse(failed, "another landing is running in this repository. Run carson land %s again when it has finished. Nothing was changed.", task)
		}
		return nil, "", refuse(failed, "the landing lock could not be taken (%v). Nothing was changed; run carson land %s again once that is cleared.", err, task)
	}
	held, found, err := readRecordFile(lockPath)
	if err != nil {
		unlock()
		return nil, "", refuse(failed, "the landing lock is held, and cannot be read (%v). Nothing was changed; run carson land %s again once that is cleared.", err, task)
	}
	if found {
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
	if err := writeRecordFile(lockPath, holder); err != nil {
		unlock()
		return nil, "", refuse(failed, "the landing lock could not be written (%v). Nothing was changed; run carson land %s again once that is cleared.", err, task)
	}
	return func() {
		os.Remove(lockPath)
		unlock()
	}, note, nil
}
