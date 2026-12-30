package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"
)

// Run the same input loop as the menus in two separate processes. Never
// invoke the real stop callback from tests: there may be an active VPN.
func TestQuitSessions(t *testing.T) {
	if dir := os.Getenv("INCY_TEST_SESSION_DIR"); dir != "" {
		s, err := joinSession(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		keys := sessionKeys(s, nil)
		fmt.Println("ready")
		if _, open := <-keys; open {
			t.Fatal("expected EOF")
		}
		return
	}
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var children []*exec.Cmd
	for range 2 {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestQuitSessions$")
		cmd.Env = append(os.Environ(), "INCY_TEST_SESSION_DIR="+dir)
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		children = append(children, cmd)
		scanner := bufio.NewScanner(out)
		if !scanner.Scan() || scanner.Text() != "ready" {
			t.Fatalf("session startup: %s", scanner.Text())
		}
	}
	called := 0
	err := quitSessions(dir, 5*time.Second, func() error {
		called++
		if s, err := joinSession(dir); err == nil {
			s.Close()
			return errors.New("new session started during quit")
		}
		return nil
	})
	if err != nil || called != 1 {
		t.Fatalf("stop calls=%d, err=%v", called, err)
	}
	for _, cmd := range children {
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	s, err := joinSession(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
}

func TestQuitPendingConnection(t *testing.T) {
	dir := t.TempDir()
	s, err := joinSession(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	input := make(chan []tuiEvent)
	keys := sessionKeys(s, input)
	input <- []tuiEvent{{key: keyEnter}}
	finished := make(chan error, 1)
	go func() {
		finished <- quitSessions(dir, 5*time.Second, func() error { return nil })
	}()
	// Simulate a UI busy connecting with another Enter queued. It must
	// discard that key on quit, then release its lock on return.
	deadline := time.Now().Add(3 * time.Second)
	for {
		if closing, err := quitting(dir); err != nil {
			t.Fatal(err)
		} else if closing {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("quit never started")
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case err := <-finished:
		t.Fatal("quit returned before pending session ended", err)
	case <-time.After(500 * time.Millisecond):
	}
	if _, open := <-keys; open {
		t.Fatal("queued input delivered after quit")
	}
	s.Close()
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
}

func TestQuitErrors(t *testing.T) {
	if code, err := Run([]string{"quit", "extra"}); code != 2 || err == nil {
		t.Fatal("accepted arguments")
	}
	dir := t.TempDir()
	s, err := joinSession(dir)
	if err != nil {
		t.Fatal(err)
	}
	failed := errors.New("stop failed")
	err = quitSessions(dir, 0, func() error { return failed })
	s.Close()
	if !errors.Is(err, failed) || err.Error() == failed.Error() {
		t.Fatal("missing timeout or stop error", err)
	}
	if err := quitSessions(dir, time.Second, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
}
