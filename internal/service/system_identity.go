package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/service/internal/syscmd"
)

func serviceAccount(name string) string {
	sum := sha256.Sum256([]byte(name))
	return fmt.Sprintf("lc-%x", sum[:6])
}

func dedicatedShell(shell string) bool {
	return shell == "/usr/sbin/nologin" || shell == "/sbin/nologin" ||
		shell == "/usr/bin/nologin" || shell == "/bin/nologin"
}

// Linux treats the all-ones UID/GID as "leave unchanged" in credential syscalls.
func dedicatedID(id int) bool {
	return id > 0 && uint64(id) < uint64(^uint32(0))
}

// ServiceIdentity verifies the same dedicated UID/GID for every root backend.
func ServiceIdentity(name string) (int, int, error) {
	if !ValidName(name) {
		return 0, 0, errors.New("invalid service name")
	}
	account := serviceAccount(name)
	u, err := user.Lookup(account)
	if err != nil {
		return 0, 0, err
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil || !dedicatedID(uid) {
		return 0, 0, errors.New("invalid service uid")
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil || !dedicatedID(gid) {
		return 0, 0, errors.New("invalid service gid")
	}
	group, err := user.LookupGroupId(u.Gid)
	if err != nil || group.Name != account || u.HomeDir != "/nonexistent" || u.Name != "lazyclash managed "+name {
		return 0, 0, errors.New("existing service account is not a dedicated lazyclash identity")
	}
	groups, err := u.GroupIds()
	if err != nil {
		return 0, 0, err
	}
	for _, group := range groups {
		if group != u.Gid {
			return 0, 0, errors.New("service account has supplementary groups")
		}
	}
	passwd, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return 0, 0, err
	}
	for line := range strings.SplitSeq(string(passwd), "\n") {
		fields := strings.Split(line, ":")
		if len(fields) == 7 && fields[0] == account && dedicatedShell(fields[6]) {
			return uid, gid, nil
		}
	}
	return 0, 0, errors.New("service account must have a nologin shell")
}

func runAccountTool(ctx context.Context, path string, args ...string) error {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = []string{"PATH=/usr/sbin:/sbin:/usr/bin:/bin", "HOME=/", "LANG=C"}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("create dedicated service identity using %s: %w", filepath.Base(path), err)
	}
	return nil
}

// BusyBox can leave the dedicated group behind if installation was interrupted
// between addgroup and adduser. Reject a group shared with an existing account.
func availableDedicatedGroup(group *user.Group) error {
	if group.Gid == "0" {
		return errors.New("refusing to reuse privileged service group")
	}
	for _, path := range []string{"/etc/group", "/etc/passwd"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for line := range strings.SplitSeq(string(raw), "\n") {
			fields := strings.Split(line, ":")
			if len(fields) == 4 && path == "/etc/group" && fields[2] == group.Gid && (fields[0] != group.Name || fields[3] != "") {
				return errors.New("dedicated service group is shared")
			}
			if len(fields) == 7 && path == "/etc/passwd" && fields[3] == group.Gid {
				return errors.New("dedicated service group already belongs to another account")
			}
		}
	}
	return nil
}

func PrepareServiceIdentity(ctx context.Context, name string) error {
	if !ValidName(name) {
		return errors.New("invalid service name")
	}
	account := serviceAccount(name)
	_, err := user.Lookup(account)
	if err == nil {
		_, _, err = ServiceIdentity(name)
		return err
	}
	var absent user.UnknownUserError
	if !errors.As(err, &absent) {
		return err
	}
	shell, err := syscmd.LookPath("nologin")
	if err != nil {
		return err
	}
	group, err := user.LookupGroup(account)
	var noGroup user.UnknownGroupError
	if err != nil && !errors.As(err, &noGroup) {
		return err
	}
	if group != nil {
		if err := availableDedicatedGroup(group); err != nil {
			return err
		}
	}
	comment := "lazyclash managed " + name
	useradd, err := syscmd.LookPath("useradd")
	if err == nil {
		groupArgs := []string{"--user-group"}
		if group != nil {
			groupArgs = []string{"--gid", account}
		}
		args := append([]string{"--system", "--no-create-home", "--comment", comment, "--home-dir", "/nonexistent", "--shell", shell}, groupArgs...)
		err = runAccountTool(ctx, useradd, append(args, account)...)
	} else if errors.Is(err, os.ErrNotExist) {
		busybox, lookupErr := syscmd.LookPath("busybox")
		if lookupErr != nil {
			return fmt.Errorf("system scope requires useradd or BusyBox adduser: %w", lookupErr)
		}
		if group == nil {
			if err := runAccountTool(ctx, busybox, "addgroup", "-S", account); err != nil {
				return err
			}
		}
		err = runAccountTool(ctx, busybox, "adduser", "-S", "-D", "-H", "-G", account, "-g", comment, "-h", "/nonexistent", "-s", shell, account)
	}
	if err != nil {
		return err
	}
	_, _, err = ServiceIdentity(name)
	return err
}
