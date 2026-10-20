package transport

import (
	"strings"
	"testing"
)

// xochitl.service has StartLimitBurst=4/600s and OnFailure=emergency.target:
// back-to-back restarts without reset-failed reboot the tablet into
// emergency mode (seen 2026-10-20, which left the toolbar broken).
func TestRestartUIResetsStartLimit(t *testing.T) {
	reset := strings.Index(RestartUICommand, "systemctl reset-failed xochitl")
	restart := strings.Index(RestartUICommand, "systemctl restart xochitl")
	if reset < 0 || restart < 0 || reset > restart {
		t.Fatalf("restart must reset the start limit first: %q", RestartUICommand)
	}
}
