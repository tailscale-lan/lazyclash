package shellproxy

import (
	"github.com/nelvko/lazyclash/internal/testutil"

	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func clearSessionMarker(t *testing.T) {
	t.Helper()
	t.Setenv(SessionVariable, "")
	testutil.NoError(t, os.Unsetenv(SessionVariable))
}

func stateManager(t *testing.T, owner Identity) *Manager {
	t.Helper()
	clearSessionMarker(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	testutil.NoError(t, err)
	m := &Manager{HomeDir: root, ConfigDir: filepath.Join(root, "config", "lazyclash", "shell"), StateDir: filepath.Join(root, "cache", "lazyclash", "shell")}
	m.caller = func() (Identity, error) { return owner, nil }
	m.attachCaller = func(shell string, pid int) (Identity, error) {
		if shell != owner.Shell || pid != owner.PID {
			return Identity{}, errors.New("wrong source owner")
		}
		return owner, nil
	}
	m.alive = func(Identity) bool { return true }
	return m
}

func testOwner(pid int) Identity {
	return Identity{UID: os.Getuid(), PID: pid, Start: "123", BootID: "test-boot", TTY: uint64(pid), Shell: "bash", PIDNamespace: "test-ns"}
}

func endpointRevision(t *testing.T, m *Manager, id string) uint64 {
	t.Helper()
	raw, err := privateRead(filepath.Join(m.sessionDir(id), "endpoint"))
	testutil.NoError(t, err)
	_, rev, err := parseEndpoint(raw)
	testutil.NoError(t, err)
	return rev
}

func ackState(t *testing.T, m *Manager, id string, request Request, failed bool) {
	t.Helper()
	code := 0
	if failed {
		code = 1
	}
	data := fmt.Appendf(nil, "2 %d %d %d %d %d - %d\n", request.Revision, bit(request.Enabled), request.Port, bit(request.Detach), code, endpointRevision(t, m, id))
	testutil.NoError(t, atomicFile(filepath.Join(m.sessionDir(id), "ack"), data))
}

func loadedState(t *testing.T, m *Manager, id string, port int) {
	t.Helper()
	var record ownerRecord
	testutil.NoError(t, readJSON(filepath.Join(m.sessionDir(id), "owner.json"), &record))
	t.Setenv(SessionVariable, fmt.Sprintf("%d:%s", record.Owner.PID, id))
	for _, name := range []string{"http_proxy", "https_proxy", "HTTP_PROXY", "HTTPS_PROXY"} {
		t.Setenv(name, fmt.Sprintf("http://127.0.0.1:%d", port))
	}
	for _, name := range []string{"all_proxy", "ALL_PROXY"} {
		t.Setenv(name, fmt.Sprintf("socks5h://127.0.0.1:%d", port))
	}
	t.Setenv("no_proxy", "original,localhost,127.0.0.1,::1")
	t.Setenv("NO_PROXY", "original,localhost,127.0.0.1,::1")
}

func TestPendingFirstSourceUsesLatestIntentAndRequiresApplicationACK(t *testing.T) {
	owner := testOwner(100)
	m := stateManager(t, owner)
	testutil.NoError(t, m.InstallCurrent())
	status, err := m.Current()
	if err != nil || !status.Installed || status.State != "off" || status.Pending || status.ActivationCommand != "" {
		t.Fatalf("install alone should leave this shell off without a source prompt: %+v, %v", status, err)
	}
	endpoint := Endpoint{Namespace: "instance-one", Host: "127.0.0.1", Port: 7890}
	testutil.NoError(t, m.Set(true, endpoint))
	status, err = m.Current()
	if err != nil || status.State != "pending" || status.Applied || !status.Desired || status.ActivationCommand == "" {
		t.Fatalf("pending = %+v, %v", status, err)
	}
	notice, err := m.TakeNotice()
	if err != nil || notice == "" {
		t.Fatalf("first notice %q %v", notice, err)
	}
	if notice, err = m.TakeNotice(); err != nil || notice != "" {
		t.Fatalf("duplicate notice %q %v", notice, err)
	}
	if err = m.Set(false, endpoint); err != nil {
		t.Fatal(err)
	}
	status, err = m.Current()
	if err != nil || status.ActivationCommand != "" {
		t.Fatalf("canceled request still suggests sourcing the hook: %+v, %v", status, err)
	}
	endpoint.Port = 8899
	if err = m.Set(true, endpoint); err != nil {
		t.Fatal(err)
	}
	if notice, err = m.TakeNotice(); err != nil || notice != "" {
		t.Fatalf("updated intent repeated notice %q %v", notice, err)
	}
	attachment, err := m.Attach("bash", owner.PID, "")
	testutil.NoError(t, err)
	request, err := m.readRequest(attachment.SessionID)
	testutil.NoError(t, err)
	if request.Port != 8899 || !request.Enabled || request.Revision != 3 {
		t.Fatalf("first source lost latest intent: %+v", request)
	}
	loadedState(t, m, attachment.SessionID, 8899)
	status, err = m.Current()
	if err != nil || status.State != "enabling" || status.Applied || status.ActivationCommand != "" {
		t.Fatalf("unacknowledged status %+v %v", status, err)
	}
	ackState(t, m, attachment.SessionID, request, true)
	if err = m.FinalizeAttach(attachment.SessionID); err == nil {
		t.Fatal("failed synchronization consumed pending request")
	}
	if _, err = m.readPending(owner); err != nil {
		t.Fatal("pending intent lost after failed application", err)
	}
	ackState(t, m, attachment.SessionID, request, false)
	if err = m.FinalizeAttach(attachment.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err = m.readPending(owner); !os.IsNotExist(err) {
		t.Fatalf("pending not migrated: %v", err)
	}
	status, err = m.Current()
	if err != nil || status.State != "on" || !status.Applied || !status.HookConfirmed {
		t.Fatalf("applied %+v %v", status, err)
	}
	if err = m.Set(false, Endpoint{Host: "127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	status, err = m.Current()
	if err != nil || status.State != "disabling" || !status.Applied {
		t.Fatalf("pending restore %+v %v", status, err)
	}
	request, err = m.readRequest(attachment.SessionID)
	testutil.NoError(t, err)
	ackState(t, m, attachment.SessionID, request, false)
	status, err = m.Current()
	if err != nil || status.State != "off" || status.Applied {
		t.Fatalf("restored %+v %v", status, err)
	}
}

func TestUndoBeforePromptDistinguishesRevisionFromEnvironmentChange(t *testing.T) {
	owner := testOwner(100)
	m := stateManager(t, owner)
	testutil.NoError(t, m.InstallCurrent())
	a, err := m.Attach("bash", owner.PID, "")
	testutil.NoError(t, err)
	ep := Endpoint{Namespace: "instance", Host: "127.0.0.1", Port: 7890}
	loadedState(t, m, a.SessionID, ep.Port)
	check := func(state string, revisionOnly bool) {
		t.Helper()
		got, err := m.Current()
		if err != nil || got.State != state || got.RevisionOnly != revisionOnly {
			t.Fatalf("want %s, revision only=%v, got %+v, %v", state, revisionOnly, got, err)
		}
	}
	ack := func() {
		t.Helper()
		request, err := m.readRequest(a.SessionID)
		testutil.NoError(t, err)
		ackState(t, m, a.SessionID, request, false)
	}
	set := func(enabled bool) {
		t.Helper()
		testutil.NoError(t, m.Set(enabled, ep))
	}
	check("disabling", false) // No observation yet.
	ack()
	set(true)
	check("enabling", false)
	set(false)
	check("disabling", true)
	ack()
	check("off", false)
	set(true)
	ack()
	check("on", false)
	set(false)
	check("disabling", false)
	set(true)
	check("enabling", true)
	ep.Port++
	set(true)
	check("enabling", false)
	ep.Port--
	t.Setenv("http_proxy", "custom")
	set(true)
	check("enabling", false)
}

func TestSessionsAndPendingAreIsolatedEvenWithInheritedMarker(t *testing.T) {
	one, two := testOwner(100), testOwner(200)
	m := stateManager(t, one)
	testutil.NoError(t, m.Install("bash"))
	n := *m
	n.caller = func() (Identity, error) { return two, nil }
	n.attachCaller = func(string, int) (Identity, error) { return two, nil }
	endpoint := Endpoint{Namespace: "instance", Host: "127.0.0.1", Port: 7890}
	testutil.NoError(t, m.Set(true, endpoint))
	first, err := m.Attach("bash", one.PID, "")
	testutil.NoError(t, err)
	loadedState(t, m, first.SessionID, 7890)
	firstRequest, err := m.readRequest(first.SessionID)
	testutil.NoError(t, err)
	ackState(t, m, first.SessionID, firstRequest, false)
	if err = n.Set(false, endpoint); err != nil {
		t.Fatal(err)
	}
	status, err := n.Current()
	if err != nil || status.Loaded || !status.Pending || status.Desired {
		t.Fatalf("inherited marker reused: %+v %v", status, err)
	}
	after, err := m.readRequest(first.SessionID)
	if err != nil || after != firstRequest {
		t.Fatalf("second terminal changed first: %+v %v", after, err)
	}
	second, err := n.Attach("bash", two.PID, "")
	testutil.NoError(t, err)
	if first.SessionID == second.SessionID {
		t.Fatal("sessions share identifier")
	}
	secondRequest, err := n.readRequest(second.SessionID)
	if err != nil || secondRequest.Enabled {
		t.Fatalf("second terminal enabled %+v %v", secondRequest, err)
	}
	if err = m.Set(false, endpoint); err != nil {
		t.Fatal(err)
	}
	unchanged, err := n.readRequest(second.SessionID)
	if err != nil || unchanged != secondRequest {
		t.Fatalf("first terminal changed second: %+v %v", unchanged, err)
	}
	endpoint.Port = 8899
	if err = m.PublishEndpoint(t.Context(), endpoint); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{first.SessionID, second.SessionID} {
		raw, err := privateRead(filepath.Join(m.sessionDir(id), "endpoint"))
		testutil.NoError(t, err)
		ep, _, err := parseEndpoint(raw)
		if err != nil || ep.Port != 8899 {
			t.Fatalf("port update %q %v", raw, err)
		}
	}
	unchanged, err = n.readRequest(second.SessionID)
	if err != nil || unchanged.Enabled {
		t.Fatalf("port update enabled terminal two: %+v %v", unchanged, err)
	}
}

func TestPortPublicationRequiresNewACKAndDetectsExternalEnvironmentChanges(t *testing.T) {
	owner := testOwner(100)
	m := stateManager(t, owner)
	testutil.NoError(t, m.Install("bash"))
	ep := Endpoint{Namespace: "instance", Host: "127.0.0.1", Port: 7890}
	testutil.NoError(t, m.Set(true, ep))
	attachment, err := m.Attach("bash", owner.PID, "")
	testutil.NoError(t, err)
	r, err := m.readRequest(attachment.SessionID)
	testutil.NoError(t, err)
	ackState(t, m, attachment.SessionID, r, false)
	loadedState(t, m, attachment.SessionID, 7890)
	ep.Port = 8899
	if err = m.PublishEndpoint(t.Context(), ep); err != nil {
		t.Fatal(err)
	}
	s, err := m.Current()
	if err != nil || s.State != "enabling" || s.MixedPort != 8899 {
		t.Fatalf("stale port ACK %+v %v", s, err)
	}
	r.Port = 8899
	ackState(t, m, attachment.SessionID, r, false)
	loadedState(t, m, attachment.SessionID, 8899)
	s, err = m.Current()
	if err != nil || s.State != "on" {
		t.Fatalf("new port ACK %+v %v", s, err)
	}
	t.Setenv("HTTP_PROXY", "user-changed")
	s, err = m.Current()
	if err != nil || s.State != "customized" || s.Applied || !s.Desired {
		t.Fatalf("external change after successful acknowledgment: %+v %v", s, err)
	}
	ackState(t, m, attachment.SessionID, r, true)
	s, err = m.Current()
	if err != nil || s.State != "error" || !s.HookConfirmed || s.Detail == "" || s.Diagnostic == nil {
		t.Fatalf("failed hook acknowledgment was treated as a user edit: %+v %v", s, err)
	}
	// A damaged receipt does not establish that the shell executed the request.
	testutil.NoError(t, atomicFile(filepath.Join(m.sessionDir(attachment.SessionID), "ack"), []byte("1 damaged 0 0 0 0 -\n")))
	s, err = m.Current()
	if err != nil || s.State != "error" || s.HookConfirmed || s.Diagnostic == nil || s.Revision == 0 || strings.Contains(s.Detail, "damaged") {
		t.Fatalf("invalid receipt was treated as a failed hook or exposed its contents: %+v %v", s, err)
	}
}

func TestAuthenticatedSessionFollowsCredentialChangesOnSamePort(t *testing.T) {
	owner := testOwner(100)
	m := stateManager(t, owner)
	testutil.NoError(t, m.Install("bash"))
	ep := Endpoint{Namespace: "instance", Host: "127.0.0.1", Port: 8899}
	path := filepath.Join(t.TempDir(), "proxy config.yaml")
	name := "user @"
	setAccount := func(password string) *url.Userinfo {
		t.Helper()
		config, err := json.Marshal(map[string][]string{"authentication": {name + ":" + password}})
		testutil.NoError(t, err)
		testutil.NoError(t, os.WriteFile(path, config, 0600))
		user := url.UserPassword(name, password)
		ep.UseCredentials(path, user)
		return user
	}
	user := setAccount("first /:%@")
	testutil.NoError(t, m.Set(true, ep))
	attachment, err := m.Attach("bash", owner.PID, "")
	testutil.NoError(t, err)
	loadedState(t, m, attachment.SessionID, ep.Port)
	ackState(t, m, attachment.SessionID, Request{Revision: 1}, false)
	if s, err := m.Current(); err != nil || s.State != "enabling" || s.Applied {
		t.Fatalf("proxy enabled before authenticated acknowledgment: %+v %v", s, err)
	}
	checkApplied := func(user *url.Userinfo) {
		t.Helper()
		info, err := m.HookUserinfo(ep.Port, ep.AuthHash)
		if err != nil || info != user.String() {
			t.Fatal("hook did not retrieve the selected, URL-escaped account")
		}
		for _, key := range []string{"http_proxy", "HTTP_PROXY", "https_proxy", "HTTPS_PROXY", "all_proxy", "ALL_PROXY"} {
			scheme := "http"
			if strings.EqualFold(key, "all_proxy") {
				scheme = "socks5h"
			}
			t.Setenv(key, fmt.Sprintf("%s://%s@127.0.0.1:%d", scheme, info, ep.Port))
		}
		ack := fmt.Appendf(nil, "2 1 1 %d 0 0 %s %d\n", ep.Port, ep.AuthHash, endpointRevision(t, m, attachment.SessionID))
		testutil.NoError(t, atomicFile(filepath.Join(attachment.SessionDir, "ack"), ack))
		s, err := m.Current()
		if err != nil || s.State != "on" || !s.Applied {
			t.Fatalf("authenticated environment not acknowledged: %s, %v", s.State, err)
		}
		for _, path := range []string{m.pendingPath(owner), filepath.Join(attachment.SessionDir, "endpoint"), filepath.Join(attachment.SessionDir, "ack")} {
			data, err := privateRead(path)
			if err != nil || strings.Contains(string(data), name) || strings.Contains(string(data), info) {
				t.Fatal("private session record contains credentials or is unreadable")
			}
		}
	}
	checkApplied(user)
	oldHash := ep.AuthHash
	user = setAccount("rotated /:%@")
	if value, err := m.HookUserinfo(ep.Port, oldHash); value != "" || err == nil {
		t.Fatal("stale endpoint resolved a replacement credential")
	}
	testutil.NoError(t, m.PublishEndpoint(t.Context(), ep))
	if s, err := m.Current(); err != nil || s.State != "enabling" || !s.Desired {
		t.Fatal("same-port credential rotation accepted the old acknowledgment")
	}
	checkApplied(user)
	t.Setenv("ALL_PROXY", "socks5h://127.0.0.1:8899")
	if s, err := m.Current(); err != nil || s.State != "customized" {
		t.Fatal("edited authenticated environment reported as applied")
	}
	testutil.NoError(t, m.Set(false, Endpoint{Namespace: ep.Namespace, Host: ep.Host}))
	if value, err := m.HookUserinfo(ep.Port, ep.AuthHash); value != "" || err == nil {
		t.Fatal("disabled request retrieved a credential")
	}
}

func TestCorruptStateDoesNotCreateDisableRequestOrConsumeIntent(t *testing.T) {
	owner := testOwner(100)
	m := stateManager(t, owner)
	testutil.NoError(t, m.Install("bash"))
	ep := Endpoint{Host: "127.0.0.1", Port: 7890}
	testutil.NoError(t, m.Set(true, ep))
	a, err := m.Attach("bash", owner.PID, "")
	testutil.NoError(t, err)
	loadedState(t, m, a.SessionID, 7890)
	path := filepath.Join(a.SessionDir, "request")
	broken := []byte("not a valid request\n")
	if err = atomicFile(path, broken); err != nil {
		t.Fatal(err)
	}
	if err = m.Set(false, Endpoint{Host: "127.0.0.1"}); err == nil {
		t.Fatal("corrupt request treated as disabled")
	}
	after, err := privateRead(path)
	if err != nil || string(after) != string(broken) {
		t.Fatalf("corrupt state overwritten %q %v", after, err)
	}
	if _, err = m.readPending(owner); err != nil {
		t.Fatal("failure consumed pending", err)
	}
}

func TestUninstallWaitsForCurrentShellRestorationACK(t *testing.T) {
	owner := testOwner(100)
	m := stateManager(t, owner)
	testutil.NoError(t, m.Install("bash"))
	testutil.NoError(t, m.Set(true, Endpoint{Host: "127.0.0.1", Port: 7890}))
	a, err := m.Attach("bash", owner.PID, "")
	testutil.NoError(t, err)
	loadedState(t, m, a.SessionID, 7890)
	id, err := m.RequestUninstall()
	if err != nil || id != a.SessionID {
		t.Fatalf("detach %q %v", id, err)
	}
	if ready, err := m.uninstallReady(id); err != nil || ready {
		t.Fatalf("premature cleanup %v %v", ready, err)
	}
	if err = m.noteUninstallFailure(id, errors.New("restoration timeout")); err != nil {
		t.Fatal(err)
	}
	if status, err := m.Current(); err != nil || !strings.Contains(status.Detail, "restoration timeout") {
		t.Fatalf("deferred cleanup reason missing %+v %v", status, err)
	}
	if err = m.Set(true, Endpoint{Host: "127.0.0.1", Port: 7890}); err == nil {
		t.Fatal("proxy request canceled uninstall restoration")
	}
	retried, err := m.RequestUninstall()
	if err != nil || retried != id {
		t.Fatalf("uninstall retry lost ticket %s %v", retried, err)
	}
	r, err := m.readRequest(id)
	testutil.NoError(t, err)
	ackState(t, m, id, r, true)
	if ready, err := m.uninstallReady(id); err != nil || ready {
		t.Fatalf("failed restoration cleanup %v %v", ready, err)
	}
	ackState(t, m, id, r, false)
	if ready, err := m.uninstallReady(id); err != nil || !ready {
		t.Fatalf("successful restoration not ready %v %v", ready, err)
	}
	clearSessionMarker(t)
	if status, err := m.Current(); err != nil || !strings.Contains(status.Detail, "restoration timeout") {
		t.Fatalf("ticket disappeared after marker cleanup %+v %v", status, err)
	}
	if err = m.FinishUninstall(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(m.sessionDir(id)); !os.IsNotExist(err) {
		t.Fatalf("detached session retained %v", err)
	}
	if _, err = os.Stat(m.uninstallTicketPath(id)); !os.IsNotExist(err) {
		t.Fatalf("uninstall ticket retained %v", err)
	}
}

func TestLoadedOtherTerminalKeepsWorkingAfterUninstall(t *testing.T) {
	one, two := testOwner(100), testOwner(200)
	m := stateManager(t, one)
	testutil.NoError(t, m.Install("bash"))
	n := *m
	n.caller = func() (Identity, error) { return two, nil }
	n.attachCaller = func(string, int) (Identity, error) { return two, nil }
	ep := Endpoint{Namespace: "instance", Host: "127.0.0.1", Port: 7890}
	testutil.NoError(t, m.Set(true, ep))
	a, err := m.Attach("bash", one.PID, "")
	testutil.NoError(t, err)
	r, err := m.readRequest(a.SessionID)
	testutil.NoError(t, err)
	ackState(t, m, a.SessionID, r, false)
	if err = m.FinalizeAttach(a.SessionID); err != nil {
		t.Fatal(err)
	}
	b, err := n.Attach("bash", two.PID, "")
	testutil.NoError(t, err)
	loadedState(t, m, b.SessionID, 7890)
	if err = n.Set(true, ep); err != nil {
		t.Fatal(err)
	}
	loadedState(t, m, a.SessionID, 7890)
	id, err := m.RequestUninstall()
	if err != nil || id != a.SessionID {
		t.Fatalf("detach %q %v", id, err)
	}
	r, err = m.readRequest(id)
	testutil.NoError(t, err)
	ackState(t, m, id, r, false)
	if err = m.FinishUninstall(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	loadedState(t, m, b.SessionID, 7890)
	if err = n.Set(false, Endpoint{Host: "127.0.0.1"}); err != nil {
		t.Fatal("other live terminal cannot disable after uninstall", err)
	}
	if err = n.Set(true, ep); err != nil {
		t.Fatal("other live terminal cannot re-enable after uninstall", err)
	}
	if _, err = n.readRequest(b.SessionID); err != nil {
		t.Fatal("other terminal state removed", err)
	}
}

func TestGCRetainsLiveSessionsAndExpiresDeadOrOldPending(t *testing.T) {
	owner := testOwner(100)
	m := stateManager(t, owner)
	testutil.NoError(t, m.ensureState())
	p := pendingRecord{Owner: owner, Enabled: true, Endpoint: Endpoint{Host: "127.0.0.1", Port: 7890}, Revision: 1, UpdatedAt: time.Now().Add(-pendingTTL - time.Second)}
	testutil.NoError(t, jsonFile(m.pendingPath(owner), p))
	a, err := m.Attach("bash", owner.PID, "")
	testutil.NoError(t, err)
	if _, err = m.readPending(owner); !os.IsNotExist(err) {
		t.Fatalf("expired pending kept: %v", err)
	}
	var record ownerRecord
	if err = readJSON(filepath.Join(a.SessionDir, "owner.json"), &record); err != nil {
		t.Fatal(err)
	}
	record.UpdatedAt = time.Now().Add(-365 * 24 * time.Hour)
	if err = jsonFile(filepath.Join(a.SessionDir, "owner.json"), record); err != nil {
		t.Fatal(err)
	}
	m.gcLocked()
	if _, err = os.Stat(a.SessionDir); err != nil {
		t.Fatal("live session expired by age", err)
	}
	m.alive = func(Identity) bool { return false }
	m.gcLocked()
	if _, err = os.Stat(a.SessionDir); !os.IsNotExist(err) {
		t.Fatalf("dead session kept: %v", err)
	}
}

func TestStateRejectsSymlinkAndWorldReadableFilesWithoutWriting(t *testing.T) {
	owner := testOwner(100)
	m := stateManager(t, owner)
	outside := filepath.Join(m.HomeDir, "outside")
	testutil.NoError(t, os.Mkdir(outside, 0700))
	testutil.NoError(t, os.MkdirAll(filepath.Dir(m.StateDir), 0700))
	testutil.NoError(t, os.Symlink(outside, m.StateDir))
	if err := m.ensureState(); err == nil {
		t.Fatal("symlink state directory accepted")
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 0 {
		t.Fatalf("symlink target modified %v %v", entries, err)
	}
	path := filepath.Join(outside, "state")
	if err = os.WriteFile(path, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = privateRead(path); err == nil {
		t.Fatal("world-readable state accepted")
	}
	if err = atomicFile(path, []byte("y")); err == nil {
		t.Fatal("unsafe existing state replaced")
	}
}

func TestProtocolRejectsMalformedRecords(t *testing.T) {
	for _, value := range []string{"", "1 0 1 127.0.0.1 7890 0", "1 1 1 evil 7890 0", "1 1 2 127.0.0.1 7890 0", "1 1 1 127.0.0.1 7890 0 extra", "1 1 1 127.0.0.1 65536 0"} {
		if _, err := parseRequest([]byte(value)); err == nil {
			t.Fatalf("accepted %q", value)
		}
	}
	for _, value := range []string{"", "2 1 1 7890 0 0 -", "2 1 1 7890 0 0 bad 1", "2 0 1 7890 0 0 - 1", "2 1 1 65536 0 0 - 1", "2 1 1 7890 3 0 - 1", "2 1 1 7890 0 256 - 1", "2 1 1 7890 0 0 - bad"} {
		if _, err := parseACK([]byte(value)); err == nil {
			t.Fatalf("accepted %q", value)
		}
	}
	if _, err := parseRequest(requestBytes(Request{Revision: 1, Host: "127.0.0.1"})); err != nil {
		t.Fatal(err)
	}
}

func TestNewAndUnsupportedCurrentDoNotCreateStorage(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	testutil.NoError(t, err)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(root, "cache"))
	m, err := New()
	testutil.NoError(t, err)
	m.caller = func() (Identity, error) { return Identity{}, errors.New("no verified terminal") }
	s, err := m.Current()
	if err != nil || s.State != "unsupported" || !strings.Contains(s.Detail, "verified") {
		t.Fatalf("unsupported %+v %v", s, err)
	}
	for _, path := range []string{m.ConfigDir, m.StateDir} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("query created %s: %v", path, err)
		}
	}
}

func TestNewRejectsLinebreakInFramedIntegrationPaths(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	testutil.NoError(t, err)
	for _, name := range []string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(name, root+"/line\nbreak")
			if _, err := New(); err == nil {
				t.Fatal("newline path accepted by newline-framed attach protocol")
			}
		})
	}
}

func TestGCRemovesInterruptedSessionTemporariesAndPreservesUnknownFiles(t *testing.T) {
	owner := testOwner(100)
	m := stateManager(t, owner)
	a, err := m.Attach("bash", owner.PID, "")
	testutil.NoError(t, err)
	for _, name := range []string{"ack.100.tmp", ".lazyclash-interrupted"} {
		if err = atomicFile(filepath.Join(a.SessionDir, name), []byte("temporary")); err != nil {
			t.Fatal(err)
		}
	}
	m.alive = func(Identity) bool { return false }
	m.gcLocked()
	if _, err = os.Stat(a.SessionDir); !os.IsNotExist(err) {
		t.Fatalf("interrupted temporaries prevented cleanup: %v", err)
	}
	m.alive = func(Identity) bool { return true }
	a, err = m.Attach("bash", owner.PID, "")
	testutil.NoError(t, err)
	if err = atomicFile(filepath.Join(a.SessionDir, "user-note"), []byte("keep")); err != nil {
		t.Fatal(err)
	}
	m.alive = func(Identity) bool { return false }
	m.gcLocked()
	for _, name := range []string{"user-note", "owner.json", "request"} {
		if _, err = os.Stat(filepath.Join(a.SessionDir, name)); err != nil {
			t.Fatalf("unknown content caused partial cleanup: %s %v", name, err)
		}
	}
	id, err := randomID()
	testutil.NoError(t, err)
	orphan := m.sessionDir(id)
	if err = secureDir(orphan); err != nil {
		t.Fatal(err)
	}
	if err = atomicFile(filepath.Join(orphan, ".lazyclash-interrupted"), []byte("temporary")); err != nil {
		t.Fatal(err)
	}
	m.gcLocked()
	if _, err = os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatalf("generated orphan retained: %v", err)
	}
}

func TestDisablingMixedListenerRestoresOnlyItsTerminalSessions(t *testing.T) {
	owner := testOwner(100)
	m := stateManager(t, owner)
	testutil.NoError(t, m.Install("bash"))
	endpoint := Endpoint{Namespace: "instance", Host: "127.0.0.1", Port: 17897}
	testutil.NoError(t, m.Set(true, endpoint))
	id, err := m.Attach("bash", owner.PID, "")
	testutil.NoError(t, err)
	request, err := m.readRequest(id.SessionID)
	if err != nil || !request.Enabled {
		t.Fatal("session was not enabled", err)
	}
	testutil.NoError(t, m.PublishEndpoint(t.Context(), Endpoint{Namespace: "other", Host: endpoint.Host}))
	current, err := m.readRequest(id.SessionID)
	if err != nil || current != request {
		t.Fatal("another instance disabled the shell", err)
	}
	endpoint.Port = 0
	testutil.NoError(t, m.PublishEndpoint(t.Context(), endpoint))
	current, err = m.readRequest(id.SessionID)
	if err != nil || current.Enabled || current.Port != 0 || current.Revision <= request.Revision {
		t.Fatal("disabling the listener did not request shell restoration", err)
	}
}

func TestNewTerminalDefaultWaitsForItsInstanceAndHonorsExplicitOff(t *testing.T) {
	owner := testOwner(132)
	m := stateManager(t, owner)
	ep := Endpoint{Namespace: "chosen", Host: "127.0.0.1", Port: 7897}
	for _, enabled := range []bool{false, true} {
		namespace := ""
		if enabled {
			namespace = ep.Namespace
		}
		session, err := m.Attach("bash", owner.PID, namespace)
		testutil.NoError(t, err)
		loadedState(t, m, session.SessionID, ep.Port)
		check := func(want bool, port int) {
			t.Helper()
			r, err := m.readRequest(session.SessionID)
			if err != nil || r.Enabled != want || r.Port != port {
				t.Fatalf("request %+v, %v", r, err)
			}
		}
		check(enabled, 0)
		testutil.NoError(t, m.PublishEndpoint(t.Context(), ep))
		check(enabled, 0)
		if !enabled {
			continue
		}
		wrong := ep
		wrong.Namespace = "other"
		if err := m.ResolveDefault(t.Context(), wrong); err == nil {
			t.Fatal("accepted another instance")
		}
		testutil.NoError(t, m.ResolveDefault(t.Context(), ep))
		check(true, ep.Port)
		testutil.NoError(t, m.Set(false, Endpoint{Host: ep.Host, Namespace: ep.Namespace}))
		testutil.NoError(t, m.ResolveDefault(t.Context(), ep))
		check(false, 0)
	}
}

func TestSessionMarkerRejectsInvalidAndInheritedState(t *testing.T) {
	owner := testOwner(100)
	m := stateManager(t, owner)
	id := strings.Repeat("a", 48)
	if _, loaded, err := m.checkedLoadedSession(owner); loaded || err != nil {
		t.Fatalf("absent marker: loaded=%v err=%v", loaded, err)
	}
	for _, tc := range []struct {
		name, marker string
		wantError    bool
	}{
		{"empty", "", true},
		{"missing PID", id, true},
		{"inherited without state", "200:" + id, false},
		{"matching PID without state", "100:" + id, true},
		{"invalid PID", "+100:" + id, true},
		{"invalid session ID", "100:abc", true},
		{"extra separator", "100:" + id + ":100", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(SessionVariable, tc.marker)
			_, loaded, err := m.checkedLoadedSession(owner)
			if loaded || (err != nil) != tc.wantError {
				t.Fatalf("loaded=%v err=%v", loaded, err)
			}
		})
	}
}

func TestBypassPublicationWaitsForEndpointReceipt(t *testing.T) {
	owner := testOwner(123)
	m := stateManager(t, owner)
	testutil.NoError(t, m.InstallCurrent())
	ep := Endpoint{Namespace: "local", Host: "127.0.0.1", Port: 17891}
	testutil.NoError(t, m.Set(true, ep))
	a, err := m.Attach(owner.Shell, owner.PID, "")
	testutil.NoError(t, err)
	r, err := m.readRequest(a.SessionID)
	testutil.NoError(t, err)
	loadedState(t, m, a.SessionID, ep.Port)
	ackState(t, m, a.SessionID, r, false)
	check := func(state string) {
		t.Helper()
		s, err := m.Current()
		if err != nil || s.State != state || s.Applied != (state == "on") || !s.Desired {
			t.Fatalf("want %s: %+v %v", state, s, err)
		}
	}
	check("on")
	for _, list := range []string{"internal.test", ""} {
		testutil.NoError(t, m.PublishBypass(ep.Namespace, list))
		check("syncing")
		for _, k := range []string{"NO_PROXY", "no_proxy"} {
			t.Setenv(k, strings.TrimSuffix("localhost,127.0.0.1,::1,"+list, ","))
		}
		check("syncing")
		ackState(t, m, a.SessionID, r, false)
		check("on")
	}
	t.Setenv("NO_PROXY", "edited")
	check("customized")
}
