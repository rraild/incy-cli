package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	selectionID          = "selected_config_id.json"
	selectionFingerprint = "selected_config_fingerprint.json"
	// INCY caches its selection in memory. Ask only the mobile app to quit
	// normally, without UI scripting or force termination.
	quitMobile = `ObjC.import('AppKit');
function apps() { return $.NSRunningApplication.runningApplicationsWithBundleIdentifier('llc.itdev.incy') }
function quitIncy() {
  const a = apps();
  if (Number(a.count) === 0) return 'ok';
  if (Number(a.count) !== 1 || !a.objectAtIndex(0).terminate) return 'busy';
  for (let i = 0; i < 30; i++) {
    delay(0.1);
    if (Number(apps().count) === 0) return 'ok';
  }
  return 'busy';
}
quitIncy()`
)

var (
	mobileUUID         = regexp.MustCompile(`^` + uuidPattern + `$`)
	errMobileSelection = errors.New("Выбор INCY изменился или не поддерживается · r обновить")
	errMobileSwitch    = errors.New("Не удалось подтвердить подключение INCY")
)

func selectionMatches(dir string, s mobileServer) bool {
	var id, fp string
	return s.fingerprint != "" && readMobileFile(dir, selectionID, 4096, &id) == nil && id == s.id &&
		readMobileFile(dir, selectionFingerprint, 4096, &fp) == nil && fp == s.fingerprint
}

// Refuse stale rows, ambiguous provider labels and unknown storage formats
// before interrupting a tunnel. Only the two selection files are writable.
func previousMobileServer(dir string, target mobileServer) (mobileServer, error) {
	rows, err := mobileServers()
	if err != nil {
		return mobileServer{}, err
	}
	var prev mobileServer
	var found bool
	seen := map[string]bool{}
	for _, s := range rows {
		if seen[s.id] || (s.id != target.id && s.Name == target.Name) {
			return mobileServer{}, errMobileSelection
		}
		seen[s.id] = true
		if s.Selected {
			prev = s
		}
		if s.id == target.id {
			found = s.fingerprint != "" && s.fingerprint == target.fingerprint && s.Name == target.Name
		}
	}
	if !found || !selectionMatches(dir, prev) {
		return mobileServer{}, errMobileSelection
	}
	return prev, nil
}

func writeMobileValue(dir, name, value string) error {
	b, err := json.Marshal(value)
	if err != nil || len(b) > 4096 {
		return errMobileSelection
	}
	f, err := os.CreateTemp(dir, ".incy-cli-*")
	if err != nil {
		return errMobileSelection
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if closeErr := f.Close(); err != nil || closeErr != nil || os.Rename(f.Name(), filepath.Join(dir, name)) != nil {
		return errMobileSelection
	}
	return nil
}

func replaceMobileSelection(dir string, from, to mobileServer) error {
	if !selectionMatches(dir, from) {
		return errMobileSelection
	}
	if from.id == to.id {
		return nil
	}
	if err := writeMobileValue(dir, selectionID, to.id); err != nil {
		return err
	}
	if err := writeMobileValue(dir, selectionFingerprint, to.fingerprint); err != nil {
		if writeMobileValue(dir, selectionID, from.id) != nil {
			return errors.New("Проверь выбор сервера в INCY")
		}
		return err
	}
	return nil
}

// The VPN service can report Connected for a previously cached server.
// Verify the provider's actual config label; never print its dictionary.
func (run mobileRunner) providerMatches(id, name string) bool {
	text, err := run(scutil, "--nc", "show", id)
	if err != nil {
		return false
	}
	for line := range strings.SplitSeq(text, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if ok && strings.TrimSpace(key) == "xray_config" {
			var cfg struct {
				Remarks string `json:"remarks"`
			}
			return json.Unmarshal([]byte(value), &cfg) == nil && cfg.Remarks == name
		}
	}
	return false
}

func (run mobileRunner) waitMobile(id, state string) error {
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		v, err := run.profile()
		if err != nil || v.id != id {
			return errMobileSwitch
		}
		if v.state == state {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return errMobileSwitch
}

func (run mobileRunner) quitMobileApp() error {
	out, err := run("/usr/bin/osascript", "-l", "JavaScript", "-e", quitMobile)
	if err != nil || strings.TrimSpace(out) != "ok" {
		return errors.New("Не удалось закрыть INCY · закрой приложение и повтори")
	}
	return nil
}

func (run mobileRunner) stopMobile(id string) error {
	if _, err := run.change(false, mobileShortcut{}, id); err != nil {
		return err
	}
	return run.waitMobile(id, "Disconnected")
}

func (run mobileRunner) startMobile(dir, id string, s mobileServer) error {
	v, err := run.profile()
	if err != nil || v.id != id || v.state != "Disconnected" || v.otherActive || !selectionMatches(dir, s) {
		return errMobileSwitch
	}
	// scutil start would reuse the old provider configuration. INCY must
	// rebuild it from the new selection. -gj keeps the terminal in front.
	_, err = run("/usr/bin/open", "-gj", "-b", "llc.itdev.incy", "incy://connect")
	if err != nil || run.waitMobile(id, "Connected") != nil || !run.providerMatches(id, s.Name) || !selectionMatches(dir, s) {
		return errMobileSwitch
	}
	return nil
}

func (run mobileRunner) restoreMobile(dir string, v mobileVPN, prev, target mobileServer) error {
	if !selectionMatches(dir, target) && !selectionMatches(dir, prev) {
		return errMobileSelection
	}
	if run.quitMobileApp() != nil || run.stopMobile(v.id) != nil {
		return errMobileSwitch
	}
	if !selectionMatches(dir, prev) {
		if err := replaceMobileSelection(dir, target, prev); err != nil {
			return err
		}
	}
	if v.state == "Connected" {
		return run.startMobile(dir, v.id, prev)
	}
	return nil
}

func (run mobileRunner) connectMobile(id string, target mobileServer) error {
	dir, err := mobileStore()
	if err != nil {
		return err
	}
	// Serialize switches from different CLI windows, without a lock file.
	d, err := os.Open(dir)
	if err != nil {
		return errMobileList
	}
	defer d.Close()
	if unix.Flock(int(d.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		return errors.New("INCY: не удалось заблокировать выбор сервера")
	}
	prev, err := previousMobileServer(dir, target)
	if err != nil {
		return err
	}
	v, err := run.profile()
	if err != nil {
		return err
	}
	if v.id != id || v.otherActive || (v.state != "Connected" && v.state != "Disconnected") {
		return errors.New("Проверь состояние VPN · r обновить")
	}
	if v.state == "Connected" {
		if !run.providerMatches(id, prev.Name) {
			return errMobileSelection
		}
		if prev.id == target.id {
			return nil
		}
	}
	if err = run.quitMobileApp(); err != nil {
		return err
	}
	if current, e := previousMobileServer(dir, target); e != nil || current.id != prev.id {
		return errMobileSelection
	}
	if v.state == "Connected" {
		if err = run.stopMobile(id); err != nil {
			return err
		}
	}
	err = replaceMobileSelection(dir, prev, target)
	if err == nil {
		err = run.startMobile(dir, id, target)
	}
	if err != nil {
		if run.restoreMobile(dir, v, prev, target) != nil {
			return errors.New("Сбой переключения и восстановления · проверь VPN в INCY")
		}
		return errors.New("Сбой подключения · прежнее состояние восстановлено")
	}
	return nil
}
