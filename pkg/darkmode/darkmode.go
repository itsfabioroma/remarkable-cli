// Package darkmode manages a temporary display inversion hook on supported tablets.
package darkmode

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	SupportedSHA256 = "9d6d844d793b6242345c7c25667451620c48b2cc28986a21049fa8d534042dd4"
	RuntimeDir      = "/run/remarkable-cli-darkmode"
	LibraryPath     = RuntimeDir + "/libdarkmode.so"
	DropInPath      = "/run/systemd/system/xochitl.service.d/90-remarkable-cli-darkmode.conf"

	dropIn = "# Managed by remarkable-cli darkmode\n[Service]\nEnvironment=\"LD_PRELOAD=" + LibraryPath + "\"\n"
)

//go:embed libdarkmode.so
var library []byte

var (
	ErrUnsupported = errors.New("unsupported darkmode firmware")
	ErrConflict    = errors.New("darkmode configuration conflict")
)

// Remote is satisfied by the SSH transport. Cloud cannot manage the display.
type Remote interface {
	RunCommand(string) (string, error)
	WriteRawFile(string, []byte) error
}

// Status distinguishes installation from a hook that has actually transformed a display update.
// Enabled can remain true after a crashed process restarts with the hook disabled.
type Status struct {
	Supported    bool   `json:"supported"`
	Enabled      bool   `json:"enabled"`
	Active       bool   `json:"active"`
	Dark         bool   `json:"dark"`
	Architecture string `json:"architecture"`
	BinarySHA256 string `json:"binarySHA256"`
	PID          int    `json:"pid"`
	ServiceState string `json:"serviceState"`
	Width        int    `json:"width,omitempty"`
	Height       int    `json:"height,omitempty"`
	Format       int    `json:"format,omitempty"`
	// Metrics are snapshots at activation or diagnostic capture, not live counters.
	Updates            uint64 `json:"updates,omitempty"`
	Pixels             uint64 `json:"pixels,omitempty"`
	ConversionNanos    uint64 `json:"conversionNanos,omitempty"`
	MaxConversionNanos uint64 `json:"maxConversionNanos,omitempty"`
	Reason             string `json:"reason,omitempty"`
}

type hookStatus struct {
	PID    int   `json:"pid"`
	Width  int   `json:"width"`
	Height int   `json:"height"`
	Format int   `json:"format"`
	Active bool  `json:"active"`
	Dark   *bool `json:"dark,omitempty"`
	// Older hooks omit these metrics; their zero values do not affect activation.
	Updates            uint64 `json:"updates"`
	Pixels             uint64 `json:"pixels"`
	ConversionNanos    uint64 `json:"conversionNanos"`
	MaxConversionNanos uint64 `json:"maxConversionNanos"`
}

type deviceState struct {
	Status
	foreignDropIn bool
	runtimeExists bool
	preload       string
	environment   string
}

// Manager installs only volatile files; reboot restores the stock display.
type Manager struct {
	remote Remote
	// Private timing hooks keep failure/recovery tests deterministic.
	attempts int
	pause    func()
}

func New(remote Remote) *Manager {
	return &Manager{remote: remote, attempts: 20, pause: func() { time.Sleep(time.Second) }}
}

func (m *Manager) Status() (Status, error) {
	state, err := m.inspect()
	if err != nil {
		return Status{}, err
	}
	if err := m.compatibility(&state.Status); err != nil {
		return Status{}, err
	}
	return state.Status, nil
}

func (m *Manager) compatibility(status *Status) error {
	raw, err := m.remote.RunCommand("uname -m && sha256sum /usr/bin/xochitl")
	if err != nil {
		return fmt.Errorf("cannot identify tablet firmware: %w", err)
	}
	fields := strings.Fields(raw)
	if len(fields) < 2 {
		return fmt.Errorf("cannot identify tablet firmware: unexpected architecture/hash response")
	}
	status.Architecture, status.BinarySHA256 = fields[0], fields[1]
	status.Supported = status.Architecture == "aarch64" && status.BinarySHA256 == SupportedSHA256
	if !status.Supported {
		status.Reason = "this xochitl build is unsupported; darkmode on requires aarch64 and SHA-256 " + SupportedSHA256
	}
	return nil
}

const inspectCommand = `set -e
systemctl show xochitl.service --property=MainPID --property=ActiveState --property=Environment
if test -d ` + RuntimeDir + `; then echo RuntimeExists=yes; fi
if test -f ` + DropInPath + `; then
  if test "$(cat ` + DropInPath + `)" = ` + "'# Managed by remarkable-cli darkmode\n[Service]\nEnvironment=\"LD_PRELOAD=" + LibraryPath + "\"'" + `; then
    echo DropIn=owned
  else
    echo DropIn=foreign
  fi
fi
pid="$(systemctl show xochitl.service --property=MainPID --value)"
if test "$pid" -gt 0 2>/dev/null && test -r "/proc/$pid/environ"; then
  tr '\000' '\n' < "/proc/$pid/environ" | sed -n 's/^LD_PRELOAD=/ProcessPreload=/p'
fi
echo HookStatus:
if test -f ` + RuntimeDir + `/status.json; then cat ` + RuntimeDir + `/status.json; fi`

func (m *Manager) inspect() (deviceState, error) {
	var state deviceState
	raw, err := m.remote.RunCommand(inspectCommand)
	if err != nil {
		return state, fmt.Errorf("cannot inspect darkmode: %w", err)
	}
	properties, hookJSON, ok := strings.Cut(raw, "HookStatus:\n")
	if !ok {
		return state, fmt.Errorf("cannot inspect darkmode: incomplete device response")
	}
	for _, line := range strings.Split(properties, "\n") {
		key, value, _ := strings.Cut(line, "=")
		switch key {
		case "MainPID":
			state.PID, err = strconv.Atoi(value)
			if err != nil {
				return state, fmt.Errorf("invalid xochitl service PID %q", value)
			}
		case "ActiveState":
			state.ServiceState = value
		case "Environment":
			state.environment = value
		case "ProcessPreload":
			state.preload = value
		case "RuntimeExists":
			state.runtimeExists = value == "yes"
		case "DropIn":
			state.Enabled = value == "owned"
			state.foreignDropIn = value == "foreign"
		}
	}
	if state.ServiceState == "" {
		return state, fmt.Errorf("cannot inspect darkmode: missing xochitl service state")
	}
	var hook hookStatus
	// A partially written or stale status file must never claim a live hook.
	if json.Unmarshal([]byte(hookJSON), &hook) == nil &&
		hook.Active && hook.PID > 0 && hook.PID == state.PID &&
		state.ServiceState == "active" && hook.Width > 0 && hook.Height > 0 {
		state.Active = true
		state.Dark = true // Earlier hooks only supported the dark display.
		if hook.Dark != nil {
			state.Dark = *hook.Dark
		}
		state.Width, state.Height, state.Format = hook.Width, hook.Height, hook.Format
		state.Updates, state.Pixels = hook.Updates, hook.Pixels
		state.ConversionNanos, state.MaxConversionNanos = hook.ConversionNanos, hook.MaxConversionNanos
	}
	switch {
	case state.foreignDropIn:
		state.Reason = "another file occupies " + DropInPath
	case state.Enabled && !state.Active:
		state.Reason = "hook has not transformed a display update for the current UI process; a restarted process uses the stock display"
	}
	return state, nil
}

// On enables inversion and verifies that the current UI process transformed a display update.
// A failed installation is rolled back before the error is returned.
func (m *Manager) On() (Status, error) {
	state, err := m.inspect()
	if err != nil {
		return Status{}, err
	}
	if err := m.compatibility(&state.Status); err != nil {
		return Status{}, err
	}
	if !state.Supported {
		return state.Status, fmt.Errorf("%w: %s", ErrUnsupported, state.Reason)
	}
	if state.foreignDropIn {
		return state.Status, fmt.Errorf("%w: %s; move that file before enabling darkmode", ErrConflict, state.Reason)
	}
	if conflictingPreload(state.preload) || conflictingEnvironment(state.environment) {
		return state.Status, fmt.Errorf("%w: xochitl already uses another LD_PRELOAD; remove it before enabling darkmode", ErrConflict)
	}
	if state.Enabled && state.Active && state.Dark {
		return state.Status, nil
	}
	if state.ServiceState != "active" || state.PID <= 0 {
		return state.Status, fmt.Errorf("xochitl is %s; restore the UI before enabling darkmode", state.ServiceState)
	}
	if len(library) < 4 || string(library[:4]) != "\x7fELF" {
		return state.Status, fmt.Errorf("embedded darkmode library is invalid; rebuild remarkable with the native library")
	}

	fail := func(cause error) (Status, error) {
		if recoveryErr := m.restore(); recoveryErr != nil {
			return state.Status, fmt.Errorf("darkmode activation failed: %w; stock display recovery also failed: %v; run remarkable darkmode off", cause, recoveryErr)
		}
		return Status{}, fmt.Errorf("darkmode activation failed; restored stock display: %w", cause)
	}
	if _, err := m.remote.RunCommand("mkdir -p " + RuntimeDir + " /run/systemd/system/xochitl.service.d && chmod 0755 " + RuntimeDir); err != nil {
		return fail(fmt.Errorf("cannot prepare runtime directory: %w", err))
	}
	if err := m.remote.WriteRawFile(LibraryPath+".tmp", library); err != nil {
		return fail(fmt.Errorf("cannot upload display library: %w", err))
	}
	if err := m.remote.WriteRawFile(RuntimeDir+"/override.tmp", []byte(dropIn)); err != nil {
		return fail(fmt.Errorf("cannot upload service override: %w", err))
	}
	if err := m.runLifecycle(activateCommand); err != nil {
		return fail(fmt.Errorf("cannot restart UI with darkmode: %w", err))
	}
	active, err := m.waitForUI(true)
	if err != nil {
		return fail(err)
	}
	active.Supported, active.Architecture, active.BinarySHA256 = state.Supported, state.Architecture, state.BinarySHA256
	return active, nil
}

const verifyOverrideCommand = `if test -e ` + DropInPath + `; then
  test "$(cat ` + DropInPath + `)" = ` + "'# Managed by remarkable-cli darkmode\n[Service]\nEnvironment=\"LD_PRELOAD=" + LibraryPath + "\"'" + `
fi`

const activateCommand = `set -e
exec 2>&1
` + verifyOverrideCommand + `
systemctl stop xochitl.service
rm -f ` + RuntimeDir + `/armed ` + RuntimeDir + `/status.json
chmod 0755 ` + LibraryPath + `.tmp
mv -f ` + LibraryPath + `.tmp ` + LibraryPath + `
chmod 0644 ` + RuntimeDir + `/override.tmp
mv -f ` + RuntimeDir + `/override.tmp ` + DropInPath + `
systemctl daemon-reload
systemctl reset-failed xochitl.service
systemctl start xochitl.service`

// Off works on unsupported firmware too, so an update never prevents recovery.
func (m *Manager) Off() (Status, error) {
	state, err := m.inspect()
	if err != nil {
		return Status{}, err
	}
	if state.foreignDropIn {
		return state.Status, fmt.Errorf("%w: %s; refusing to remove an unrelated override", ErrConflict, state.Reason)
	}
	if state.Enabled || state.Active || state.runtimeExists || state.preload == LibraryPath {
		if err := m.restore(); err != nil {
			return state.Status, fmt.Errorf("cannot restore stock display: %w; retry remarkable darkmode off", err)
		}
	}
	return m.Status()
}

// Only remove the exact override we own. Stop the UI before deleting its runtime
// files, so a final frame cannot recreate status.json after cleanup.
const restoreCommand = `set -e
exec 2>&1
` + verifyOverrideCommand + `
if test -e ` + DropInPath + `; then
  rm -f ` + DropInPath + `
fi
systemctl daemon-reload
systemctl stop xochitl.service
rm -rf ` + RuntimeDir + `
systemctl reset-failed xochitl.service
systemctl start xochitl.service`

func (m *Manager) restore() error {
	if err := m.runLifecycle(restoreCommand); err != nil {
		return err
	}
	_, err := m.waitForUI(false)
	return err
}

func (m *Manager) runLifecycle(command string) error {
	out, err := m.remote.RunCommand(command)
	if err != nil {
		if detail := strings.TrimSpace(out); detail != "" {
			return fmt.Errorf("%w: %s", err, detail)
		}
	}
	return err
}

func (m *Manager) waitForUI(wantActive bool) (Status, error) {
	var last Status
	var lastErr error
	previousPID := 0
	for i := 0; i < m.attempts; i++ {
		if i > 0 {
			m.pause()
		}
		state, err := m.inspect()
		if err != nil {
			lastErr = err
			previousPID = 0
			continue
		}
		last, lastErr = state.Status, nil
		healthy := state.ServiceState == "active" && state.PID > 0
		if wantActive {
			healthy = healthy && state.Enabled && state.Active
		} else {
			healthy = healthy && !state.Enabled && !state.Active && state.preload != LibraryPath
		}
		// Require the same healthy process in consecutive samples, catching
		// immediate crashes and the startup guard's stock fallback.
		if healthy && previousPID == state.PID {
			return last, nil
		}
		previousPID = 0
		if healthy {
			previousPID = state.PID
		}
	}
	if lastErr != nil {
		return last, fmt.Errorf("timed out checking UI health: %w", lastErr)
	}
	return last, fmt.Errorf("UI did not become healthy (state=%s, pid=%d, enabled=%t, active=%t)", last.ServiceState, last.PID, last.Enabled, last.Active)
}

func conflictingPreload(value string) bool {
	// ld.so accepts both spaces and colons between preload libraries.
	for _, name := range strings.FieldsFunc(value, func(r rune) bool { return r == ':' || r == ' ' || r == '\t' }) {
		if name != LibraryPath {
			return true
		}
	}
	return false
}

func conflictingEnvironment(value string) bool {
	// systemctl show quotes assignments containing spaces. Preserve spaces
	// inside an assignment so a second preload library cannot be overlooked.
	for _, field := range environmentFields(value) {
		if assignment, ok := strings.CutPrefix(field, "LD_PRELOAD="); ok && conflictingPreload(assignment) {
			return true
		}
	}
	return false
}

func environmentFields(value string) []string {
	var fields []string
	var field strings.Builder
	var quote rune
	escaped := false
	for _, ch := range value {
		switch {
		case escaped:
			field.WriteRune(ch)
			escaped = false
		case ch == '\\':
			escaped = true
		case quote != 0:
			if ch == quote {
				quote = 0
			} else {
				field.WriteRune(ch)
			}
		case ch == '"' || ch == '\'':
			quote = ch
		case ch == ' ' || ch == '\t':
			if field.Len() > 0 {
				fields = append(fields, field.String())
				field.Reset()
			}
		default:
			field.WriteRune(ch)
		}
	}
	if field.Len() > 0 {
		fields = append(fields, field.String())
	}
	return fields
}
