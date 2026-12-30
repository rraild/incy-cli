package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"incy-cli/internal/bridge"
)

var errQuitting = errors.New("incy-cli quit is in progress")

// An open TUI or pending connection holds a shared session lock. quit holds
// the other lock exclusively until all UIs have restored their terminals and
// any pending connections have published their status. Both locks are
// released by the OS on a crash; no PID files or process killing required.
func sessionLock(dir, name string, exclusive bool) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	locked, err := trySessionLock(f, exclusive)
	if !locked {
		f.Close()
		return nil, err
	}
	return f, nil
}

func quitting(dir string) (bool, error) {
	f, err := sessionLock(dir, "quit.lock", false)
	if f == nil {
		return true, err
	}
	f.Close()
	return false, nil
}

func beginSession() (*os.File, error) {
	dir, err := bridge.StateDir()
	if err != nil {
		return nil, err
	}
	return joinSession(dir)
}

func joinSession(dir string) (*os.File, error) {
	f, err := sessionLock(dir, "sessions.lock", false)
	if err != nil {
		return nil, err
	}
	if f != nil {
		closing, err := quitting(dir)
		if !closing {
			return f, nil
		}
		f.Close()
		if err != nil {
			return nil, err
		}
	}
	return nil, errQuitting
}

// Deliver the same EOF used for a closed terminal, including while a picker
// has focus. The caller releases the lock after its normal deferred cleanup.
func sessionKeys(session *os.File, input <-chan []tuiEvent) <-chan []tuiEvent {
	keys := make(chan []tuiEvent)
	dir := filepath.Dir(session.Name())
	go func() {
		defer close(keys)
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		var pending []tuiEvent
		var send chan []tuiEvent
		receive := input
		for {
			select {
			case <-tick.C:
				if closing, err := quitting(dir); err == nil && closing {
					return
				}
			case batch, ok := <-receive:
				if !ok {
					return
				}
				// Keep watching for quit while the UI is busy connecting.
				pending, send, receive = batch, keys, nil
			case send <- pending:
				pending, send, receive = nil, nil, input
			}
		}
	}()
	return keys
}

func cmdQuit(args []string) (int, error) {
	if len(args) != 0 {
		return 2, errors.New("usage: incy-cli quit")
	}
	dir, err := bridge.StateDir()
	if err == nil {
		err = quitSessions(dir, 30*time.Second, bridge.StopAll)
	}
	if err != nil {
		return 1, err
	}
	fmt.Println("incy-cli stopped")
	return 0, nil
}

func quitSessions(dir string, timeout time.Duration, stop func() error) error {
	deadline := time.Now().Add(timeout)
	// A UI may briefly hold a shared lock while checking for shutdown.
	for {
		f, err := sessionLock(dir, "quit.lock", true)
		if err != nil {
			return err
		}
		if f != nil {
			defer f.Close()
			break
		}
		if time.Now().After(deadline) {
			return errors.New("another quit is still running")
		}
		time.Sleep(50 * time.Millisecond)
	}
	for {
		f, err := sessionLock(dir, "sessions.lock", true)
		if err != nil {
			return err
		}
		if f != nil {
			defer f.Close()
			return stop()
		}
		if time.Now().After(deadline) {
			return errors.Join(errors.New("timed out waiting for an incy-cli session; check status and retry quit"), stop())
		}
		time.Sleep(50 * time.Millisecond)
	}
}
