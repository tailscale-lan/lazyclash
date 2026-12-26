package process

import (
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestReadStatFieldsAfterProcessName(t *testing.T) {
	// The process name includes both whitespace and several parentheses.
	raw := "420 (process (worker) ) name) S 52 420 17 -123 " + strings.Repeat("0 ", 14) + "1234567890 0 0\n"
	got, err := parseStat(raw)
	want := Stat{State: 'S', ParentPID: 52, SessionID: 17, TTY: -123, StartTicks: 1234567890}
	if err != nil || got != want {
		t.Fatalf("parseStat = %+v, %v, want %+v", got, err, want)
	}
	for _, invalid := range []string{
		"420 no process name",
		"420 (short) S 52",
		strings.Replace(raw, " S ", " SS ", 1),
		strings.Replace(raw, " 52 ", " unknown ", 1),
		strings.Replace(raw, " -123 ", " unknown ", 1),
		strings.Replace(raw, " 1234567890 ", " -1 ", 1),
	} {
		if _, err := parseStat(invalid); err == nil {
			t.Errorf("malformed stat accepted: %q", invalid)
		}
	}
}

func TestCurrentProcessAndNamespaces(t *testing.T) {
	stat, err := ReadStat(0)
	session, sessionErr := unix.Getsid(0)
	if err != nil || sessionErr != nil || stat.ParentPID != os.Getppid() || stat.SessionID != session || stat.StartTicks == 0 {
		t.Fatalf("current stat = %+v, %v, session = %d, %v", stat, err, session, sessionErr)
	}
	if boot, err := BootID(); err != nil || boot == "" || strings.ContainsAny(boot, " \t\n") {
		t.Fatalf("boot ID = %q, %v", boot, err)
	}
	for _, namespace := range []Namespace{PIDNamespace, NetworkNamespace} {
		mine, err := NamespaceID(0, namespace)
		byPID, pidErr := NamespaceID(os.Getpid(), namespace)
		if err != nil || pidErr != nil || mine == "" || byPID != mine {
			t.Fatalf("%s namespace: self=%q %v, by PID=%q %v", namespace, mine, err, byPID, pidErr)
		}
	}
	if executable, err := os.Executable(); err != nil || !RunsExecutable(os.Getpid(), executable) || !SharesNetworkNamespace(os.Getpid()) {
		t.Fatalf("current executable or namespace was not verified: %v", err)
	}
}
