//go:build !windows

package bridge

import "errors"

func elevateDaemon(string, []string) (bool, error) { return false, errors.New("TUN requires Windows") }
func prepareTUN(string) error                      { return errors.New("TUN requires Windows") }
func TUNReady() bool                               { return false }
func waitTUN() error                               { return errors.New("TUN requires Windows") }
func lockDaemon() (func(), error)                  { return func() {}, nil }
