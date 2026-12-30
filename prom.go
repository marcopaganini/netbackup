// This file is part of netbackup, a frontend to simplify periodic backups.
// For further information, check https://github.com/marcopaganini/netbackup
//
// (C) 2015-2026 by Marco Paganini <paganini AT paganini DOT net>

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"time"
)

// exists returns true if the file exists, false otherwise.
func exists(fname string) bool {
	if _, err := os.Stat(fname); errors.Is(err, os.ErrNotExist) {
		return false
	}
	return true
}

// writeNodeTextFile writes a record in a prometheus node-exporter
// compatible "textfile" format. The record is formatted as:
//
// backup{name="foobar", job="netbackup", status="success"} <timestamp>
//
// Existing lines with the same format and name will be overwritten.
// All other lines will remain intact.
//
// The function employs Flock() on a separate lockfile to prevent race
// conditions when modifying the original file. All writes go into a temporary
// file that is atomically renamed to the final name once work is done.
func writeNodeTextFile(textfile string, name string) error {
	dirname, fname := filepath.Split(textfile)

	// Create a textfile under /tmp and Flock it.
	lockfile := filepath.Join("/tmp", fname+".lock")
	lock, err := os.OpenFile(lockfile, os.O_RDWR|os.O_CREATE, 0755)
	if err != nil {
		return fmt.Errorf("error opening lockfile: %v", err)
	}
	defer lock.Close()

	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)

	data := []byte{}
	if exists(textfile) {
		data, err = os.ReadFile(textfile)
		if err != nil {
			return fmt.Errorf("error reading textfile: %v", err)
		}
	}

	// Rebuild output without any previous lines with the same name
	// and the new line added with the current unix timestamp.
	quotedName := regexp.QuoteMeta(fmt.Sprintf("%q", name))
	matchname, err := regexp.Compile(`backup[\s]*{.*name=` + quotedName + `.*`)
	if err != nil {
		return err
	}

	output := []byte{}
	for _, line := range bytes.Split(data, []byte("\n")) {
		// See https://github.com/golang/go/issues/35130
		// To understand why this BS is needed here.
		if len(line) == 0 {
			continue
		}
		// Don't copy our own lines.
		if matchname.Match(line) {
			continue
		}
		output = append(output, line...)
		output = append(output, byte('\n'))
	}
	// Add our line.
	now := time.Now().Unix()
	s := fmt.Sprintf("backup{name=%q, job=\"netbackup\", status=\"success\"} %d\n", name, now)
	output = append(output, []byte(s)...)

	// Write to temporary file and rename it to the original file name.
	tempdir := dirname
	if dirname == "" {
		tempdir = "./"
	}
	temp, err := os.CreateTemp(tempdir, fname)
	if err != nil {
		return fmt.Errorf("error creating temp file: %v", err)
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	if err := os.Chmod(temp.Name(), 0664); err != nil {
		return err
	}

	_, err = temp.Write(output)
	if err != nil {
		return fmt.Errorf("error writing to temp file: %v", err)
	}
	temp.Close()

	if err := os.Rename(temp.Name(), textfile); err != nil {
		return fmt.Errorf("error renaming temp file: %v", err)
	}

	return nil
}
