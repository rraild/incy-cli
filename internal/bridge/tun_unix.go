//go:build !windows

package bridge

import (
	"errors"
	"io"
)

func elevateDaemon(string, []string) (bool, error) { return false, errors.New("TUN requires Windows") }
func prepareTUN(string) error                      { return errors.New("TUN requires Windows") }
func TUNReady() bool                               { return false }
func waitTUN() error                               { return errors.New("TUN requires Windows") }
func lockDaemon() (func(), error)                  { return func() {}, nil }

func RunService() error                       { return errors.New("service requires Windows") }
func ServiceCommand(string, io.Writer) error  { return errors.New("service requires Windows") }
func ServiceInstalled() bool                  { return false }
func serviceStatus() *Status                  { return nil }
func startService(SpawnOpts) (*Status, error) { return nil, nil }
func stopService(*Status) error               { return errors.New("service requires Windows") }
func ProfileKey(string, string) string        { return "" }
func CheckProfile(string) error               { return nil }
