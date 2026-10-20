package darkmode

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

type fakeRemote struct {
	arch        string
	hash        string
	state       deviceState
	hook        hookStatus
	hookJSON    string
	malformed   bool
	calls       []string
	writes      map[string][]byte
	failUpload  string
	failCommand string
	fallback    bool
}

func newFakeRemote() *fakeRemote {
	return &fakeRemote{
		arch: "aarch64",
		hash: SupportedSHA256,
		state: deviceState{Status: Status{
			PID:          10,
			ServiceState: "active",
		}},
		writes: map[string][]byte{},
	}
}

func (r *fakeRemote) RunCommand(command string) (string, error) {
	r.calls = append(r.calls, command)
	if r.failCommand == command {
		return "", errors.New("remote command failed")
	}
	switch command {
	case "uname -m && sha256sum /usr/bin/xochitl":
		return r.arch + "\n" + r.hash + "  /usr/bin/xochitl\n", nil
	case inspectCommand:
		raw := fmt.Sprintf("MainPID=%d\nActiveState=%s\nEnvironment=%s\nProcessPreload=%s\n",
			r.state.PID, r.state.ServiceState, r.state.environment, r.state.preload)
		if r.state.Enabled {
			raw += "DropIn=owned\n"
		}
		if r.state.foreignDropIn {
			raw += "DropIn=foreign\n"
		}
		if r.state.runtimeExists {
			raw += "RuntimeExists=yes\n"
		}
		raw += "HookStatus:\n"
		if r.malformed {
			return raw + `{"active":true,`, nil
		}
		if r.hookJSON != "" {
			return raw + r.hookJSON, nil
		}
		data, _ := json.Marshal(r.hook)
		return raw + string(data), nil
	case activateCommand:
		r.state.Enabled, r.state.runtimeExists = true, true
		r.state.preload = LibraryPath
		r.state.PID++
		r.hook = hookStatus{Active: true, PID: r.state.PID, Width: 1620, Height: 2160, Format: 4, Updates: 1}
		if r.fallback {
			r.state.PID++ // systemd restarted the process; status belongs to the crashed one.
		}
		return "", nil
	case restoreCommand:
		r.state.Enabled, r.state.runtimeExists = false, false
		r.state.preload = ""
		r.state.PID++
		r.hook = hookStatus{}
		return "", nil
	default:
		if strings.HasPrefix(command, "mkdir -p ") {
			return "", nil
		}
		return "", fmt.Errorf("unexpected remote command %q", command)
	}
}

func (r *fakeRemote) WriteRawFile(path string, data []byte) error {
	r.calls = append(r.calls, "write "+path)
	if r.failUpload == path {
		return errors.New("upload interrupted")
	}
	r.writes[path] = append([]byte(nil), data...)
	return nil
}

func testManager(remote Remote) *Manager {
	m := New(remote)
	m.attempts = 3
	m.pause = func() {}
	return m
}

func TestStatusRequiresCurrentPIDAndValidFrame(t *testing.T) {
	for _, tc := range []struct {
		name      string
		hookPID   int
		width     int
		malformed bool
		active    bool
	}{
		{"current frame", 10, 1620, false, true},
		{"crashed process", 9, 1620, false, false},
		{"uninitialized frame", 10, 0, false, false},
		{"partial status", 10, 1620, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newFakeRemote()
			r.state.Enabled, r.state.runtimeExists = true, true
			r.hook = hookStatus{Active: true, PID: tc.hookPID, Width: tc.width, Height: 2160, Format: 4}
			r.malformed = tc.malformed
			status, err := testManager(r).Status()
			if err != nil {
				t.Fatal(err)
			}
			if !status.Supported || !status.Enabled || status.Active != tc.active {
				t.Fatalf("unexpected status: %+v", status)
			}
			for _, call := range r.calls {
				if call != inspectCommand && call != "uname -m && sha256sum /usr/bin/xochitl" {
					t.Fatalf("status mutated device: %s", call)
				}
			}
		})
	}
}

func TestStatusReadsConversionSnapshotAndAcceptsLegacyHook(t *testing.T) {
	for _, tc := range []struct {
		name               string
		hookJSON           string
		updates            uint64
		pixels             uint64
		conversionNanos    uint64
		maxConversionNanos uint64
	}{
		{
			name:               "conversion snapshot",
			hookJSON:           `{"pid":10,"width":1620,"height":2160,"format":4,"active":true,"updates":17,"pixels":9876543210,"conversionNanos":8765432109,"maxConversionNanos":123456}`,
			updates:            17,
			pixels:             9876543210,
			conversionNanos:    8765432109,
			maxConversionNanos: 123456,
		},
		{
			name:     "legacy batch snapshot",
			hookJSON: `{"pid":10,"width":1620,"height":2160,"format":4,"active":true,"batches":99}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newFakeRemote()
			r.state.Enabled = true
			r.hookJSON = tc.hookJSON
			status, err := testManager(r).Status()
			if err != nil {
				t.Fatal(err)
			}
			if !status.Active || status.Updates != tc.updates || status.Pixels != tc.pixels ||
				status.ConversionNanos != tc.conversionNanos || status.MaxConversionNanos != tc.maxConversionNanos {
				t.Fatalf("unexpected conversion snapshot: %+v", status)
			}
			data, err := json.Marshal(status)
			if err != nil {
				t.Fatal(err)
			}
			var output map[string]json.RawMessage
			if err := json.Unmarshal(data, &output); err != nil {
				t.Fatal(err)
			}
			if _, ok := output["batches"]; ok {
				t.Fatal("legacy batch count must not be presented as a conversion count")
			}
			for key, expected := range map[string]uint64{
				"updates":            tc.updates,
				"pixels":             tc.pixels,
				"conversionNanos":    tc.conversionNanos,
				"maxConversionNanos": tc.maxConversionNanos,
			} {
				var got uint64
				if encoded, ok := output[key]; ok {
					if err := json.Unmarshal(encoded, &got); err != nil {
						t.Fatalf("invalid %s: %v", key, err)
					}
				}
				if got != expected {
					t.Fatalf("%s = %d, want %d", key, got, expected)
				}
			}
		})
	}
}

func TestStatusSeparatesRunningHelperFromSelectedAppearance(t *testing.T) {
	for _, selected := range []bool{false, true} {
		r := newFakeRemote()
		r.state.Enabled = true
		r.hook = hookStatus{PID: r.state.PID, Active: true, Width: 1620, Height: 2160, Dark: &selected}
		status, err := testManager(r).Status()
		if err != nil {
			t.Fatal(err)
		}
		if !status.Active || status.Dark != selected {
			t.Fatalf("selected %v: unexpected status %+v", selected, status)
		}
	}
}

func TestOnRestoresDarkAfterTabletMenuSelectedLight(t *testing.T) {
	r := newFakeRemote()
	r.state.Enabled = true
	light := false
	r.hook = hookStatus{PID: r.state.PID, Active: true, Width: 1620, Height: 2160, Dark: &light}
	status, err := testManager(r).On()
	if err != nil {
		t.Fatal(err)
	}
	if !status.Active || !status.Dark || status.PID != 11 {
		t.Fatalf("on did not restore dark appearance: %+v", status)
	}
}

func TestOnRejectsUnsupportedFirmwareWithoutWrites(t *testing.T) {
	for _, arch := range []string{"aarch64", "armv7l"} {
		t.Run(arch, func(t *testing.T) {
			r := newFakeRemote()
			r.arch = arch
			r.hash = strings.Repeat("0", 64)
			_, err := testManager(r).On()
			if !errors.Is(err, ErrUnsupported) {
				t.Fatalf("expected unsupported error, got %v", err)
			}
			if len(r.calls) != 2 || len(r.writes) != 0 {
				t.Fatal("unsupported firmware caused a write")
			}
		})
	}
}

func TestOnRejectsPreloadConflictWithoutWrites(t *testing.T) {
	for _, tc := range []struct{ preload, environment string }{
		{"/other.so", ""},
		{LibraryPath + ":/other.so", ""},
		{"", "LD_PRELOAD=/other.so"},
		{"", `"LD_PRELOAD=` + LibraryPath + ` /other.so"`},
		{"", `OTHER=value LD_PRELOAD="/other.so" QT_LOGGING_RULES=foo`},
	} {
		t.Run(tc.preload+tc.environment, func(t *testing.T) {
			r := newFakeRemote()
			r.state.preload, r.state.environment = tc.preload, tc.environment
			_, err := testManager(r).On()
			if !errors.Is(err, ErrConflict) || len(r.calls) != 2 || len(r.writes) != 0 {
				t.Fatalf("expected conflict without writes, got %v (%d calls)", err, len(r.calls))
			}
		})
	}
}

func TestForeignOverrideIsNeverRemoved(t *testing.T) {
	for _, on := range []bool{false, true} {
		r := newFakeRemote()
		r.state.foreignDropIn = true
		m := testManager(r)
		var err error
		if on {
			_, err = m.On()
		} else {
			_, err = m.Off()
		}
		if !errors.Is(err, ErrConflict) {
			t.Fatalf("expected conflict, got %v", err)
		}
		for _, command := range r.calls {
			if command == restoreCommand || command == activateCommand || strings.HasPrefix(command, "write ") {
				t.Fatalf("foreign override was modified by %s", command)
			}
		}
	}
}

func TestOnInstallsAtomicallyAndIsIdempotent(t *testing.T) {
	r := newFakeRemote()
	m := testManager(r)
	status, err := m.On()
	if err != nil {
		t.Fatal(err)
	}
	if !status.Supported || !status.Enabled || !status.Active || status.PID != 11 {
		t.Fatalf("unexpected activated status: %+v", status)
	}
	if string(r.writes[RuntimeDir+"/override.tmp"]) != dropIn {
		t.Fatal("wrong service override")
	}
	if got := r.writes[LibraryPath+".tmp"]; len(got) < 4 || string(got[:4]) != "\x7fELF" {
		t.Fatal("embedded native library was not uploaded")
	}
	firstWrite, activation := -1, -1
	for i, call := range r.calls {
		if strings.HasPrefix(call, "write ") && firstWrite < 0 {
			firstWrite = i
		}
		if call == activateCommand {
			activation = i
		}
	}
	if firstWrite < 0 || activation <= firstWrite {
		t.Fatal("activation happened before staging")
	}
	previousCalls := len(r.calls)
	if _, err := m.On(); err != nil {
		t.Fatal(err)
	}
	if len(r.calls)-previousCalls != 2 {
		t.Fatal("on restarted an already active display")
	}
}

func TestFailedActivationRestoresStockDisplay(t *testing.T) {
	for _, failure := range []string{"library upload", "override upload", "restart", "crash fallback"} {
		t.Run(failure, func(t *testing.T) {
			r := newFakeRemote()
			switch failure {
			case "library upload":
				r.failUpload = LibraryPath + ".tmp"
			case "override upload":
				r.failUpload = RuntimeDir + "/override.tmp"
			case "restart":
				r.failCommand = activateCommand
			case "crash fallback":
				r.fallback = true
			}
			_, err := testManager(r).On()
			if err == nil || !strings.Contains(err.Error(), "restored stock display") {
				t.Fatalf("expected recovery error, got %v", err)
			}
			if r.state.Enabled || r.state.runtimeExists || r.state.preload != "" {
				t.Fatal("failed activation left runtime state enabled")
			}
			if countCalls(r.calls, restoreCommand) != 1 {
				t.Fatal("failed activation did not recover exactly once")
			}
		})
	}
}

func TestRecoveryFailureIsReported(t *testing.T) {
	r := newFakeRemote()
	r.failUpload, r.failCommand = LibraryPath+".tmp", restoreCommand
	_, err := testManager(r).On()
	if err == nil || !strings.Contains(err.Error(), "recovery also failed") ||
		!strings.Contains(err.Error(), "remarkable darkmode off") {
		t.Fatalf("missing recovery failure and next action: %v", err)
	}
}

func TestOffRecoversOnUnsupportedFirmwareAndIsIdempotent(t *testing.T) {
	r := newFakeRemote()
	r.hash = strings.Repeat("0", 64)
	r.state.Enabled, r.state.runtimeExists = true, true
	r.state.preload = LibraryPath
	r.hook = hookStatus{PID: 9, Active: true, Width: 1620, Height: 2160}
	m := testManager(r)
	status, err := m.Off()
	if err != nil {
		t.Fatal(err)
	}
	if status.Supported || status.Enabled || status.Active {
		t.Fatalf("unexpected restored status: %+v", status)
	}
	if _, err := m.Off(); err != nil {
		t.Fatal(err)
	}
	if countCalls(r.calls, restoreCommand) != 1 {
		t.Fatal("off restarted an already stock display")
	}
}

func TestStopsUIBeforeRemovingRuntimeFiles(t *testing.T) {
	for _, command := range []string{activateCommand, restoreCommand} {
		stop := strings.Index(command, "systemctl stop")
		remove := strings.Index(command, "rm -")
		// restore removes the drop-in first, then stops before runtime cleanup.
		if command == restoreCommand {
			remove = strings.Index(command, "rm -rf "+RuntimeDir)
		}
		if stop < 0 || remove < stop {
			t.Fatal("runtime state could be removed while the old hook is still running")
		}
	}
	if strings.Contains(dropIn, "Restart=") || strings.Contains(dropIn, "ExecStart=") {
		t.Fatal("override changes more than the preload environment")
	}
}

func countCalls(calls []string, wanted string) int {
	count := 0
	for _, call := range calls {
		if call == wanted {
			count++
		}
	}
	return count
}
