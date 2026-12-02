// Copyright 2021 Synology Inc.

package driver

import (
	"strings"
	"testing"
)

// iscsiadm_session uses CombinedOutput and exits 0 even when a session
// disappears mid-listing. stderr such as "iscsiadm: Could not lookup
// devpath for session5. Possible sysfs incompatibility." and the reported
// "iscsiadm: could not read session targetname: 5" then sit in the same
// buffer as real sessions (#161). A tcp line whose target has no ':' must
// be ignored on its own, while an iser session beside the tcp one is kept.
func TestParseSessionsSkipsWarningsMixedIntoSessionOutput(t *testing.T) {
	const iserIqn = "iqn.2000-01.com.synology:iser.target"
	input := strings.Join([]string{
		"iscsiadm: Could not lookup devpath for session5. Possible sysfs incompatibility.",
		"iscsiadm: could not read session targetname: 5",
		"tcp: [4] " + testPortal + ",1 eui.0011223344556677 (non-flash)",
		sessionLine(testIqn),
		"iser: [3] " + testPortal + ",1 " + iserIqn + " (non-flash)",
	}, "\n")

	sessions := parseSessions(input)

	want := []iscsiSession{
		{Protocol: "tcp", Id: 1, Portal: testPortal, Iqn: testIqn, Name: "test.target"},
		{Protocol: "iser", Id: 3, Portal: testPortal, Iqn: iserIqn, Name: "iser.target"},
	}
	if len(sessions) != len(want) {
		t.Fatalf("expected the tcp and iser sessions, other lines skipped, got %+v", sessions)
	}
	for i := range want {
		if sessions[i] != want[i] {
			t.Errorf("session %d = %+v, want %+v", i, sessions[i], want[i])
		}
	}
}
