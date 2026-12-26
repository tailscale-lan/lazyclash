package process

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Stat struct {
	State      byte
	ParentPID  int
	SessionID  int
	TTY        int64
	StartTicks uint64
}

func processDir(pid int) string {
	if pid == 0 {
		return "/proc/self"
	}
	return filepath.Join("/proc", strconv.Itoa(pid))
}

// ReadStat reads selected fields from /proc/PID/stat. PID zero selects self.
func ReadStat(pid int) (Stat, error) {
	raw, err := os.ReadFile(filepath.Join(processDir(pid), "stat"))
	if err != nil {
		return Stat{}, err
	}
	return parseStat(string(raw))
}

func parseStat(raw string) (Stat, error) {
	// comm is parenthesized and can contain whitespace and closing parentheses.
	start, end := strings.IndexByte(raw, '('), strings.LastIndexByte(raw, ')')
	if start < 0 || end <= start {
		return Stat{}, errors.New("invalid Linux process stat")
	}
	fields := strings.Fields(raw[end+1:])
	if len(fields) < 20 {
		return Stat{}, errors.New("truncated Linux process stat")
	}
	if len(fields[0]) != 1 {
		return Stat{}, errors.New("invalid Linux process state")
	}
	parent, err := strconv.Atoi(fields[1])
	if err != nil {
		return Stat{}, err
	}
	session, err := strconv.Atoi(fields[3])
	if err != nil {
		return Stat{}, err
	}
	tty, err := strconv.ParseInt(fields[4], 10, 64)
	if err != nil {
		return Stat{}, err
	}
	startTime, err := strconv.ParseUint(fields[19], 10, 64)
	if err != nil {
		return Stat{}, err
	}
	return Stat{State: fields[0][0], ParentPID: parent, SessionID: session, TTY: tty, StartTicks: startTime}, nil
}

func BootID() (string, error) {
	raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(raw)), err
}

type Namespace string

const (
	PIDNamespace     Namespace = "pid"
	NetworkNamespace Namespace = "net"
)

func namespacePath(pid int, namespace Namespace) string {
	return filepath.Join(processDir(pid), "ns", string(namespace))
}

// NamespaceID returns the procfs namespace link target. PID zero selects self.
func NamespaceID(pid int, namespace Namespace) (string, error) {
	return os.Readlink(namespacePath(pid, namespace))
}

func SharesNetworkNamespace(pid int) bool {
	return sameFile(namespacePath(0, NetworkNamespace), namespacePath(pid, NetworkNamespace))
}

func RunsExecutable(pid int, executable string) bool {
	return sameFile(executable, filepath.Join(processDir(pid), "exe"))
}

func sameFile(first, second string) bool {
	a, err := os.Stat(first)
	if err != nil {
		return false
	}
	b, err := os.Stat(second)
	return err == nil && os.SameFile(a, b)
}
