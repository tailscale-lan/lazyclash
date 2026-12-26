package sysproxy

import (
	"context"
	"errors"
	"maps"
	"os"
	"strconv"
	"testing"
)

func TestCallerDesktopRequiresOwnLocalGraphicalLogin(t *testing.T) {
	tests := []struct {
		name  string
		uid   int
		env   map[string]string
		props map[string]string
		want  string
	}{
		{name: "local GNOME Wayland", uid: 1000, want: "gnome"},
		{name: "Ubuntu login", uid: 1000, props: map[string]string{"Desktop": "ubuntu"}, want: "gnome"},
		{name: "GNOME Flashback login", uid: 1000, props: map[string]string{"Desktop": "gnome-flashback-metacity"}, want: "gnome"},
		{name: "local KDE X11", uid: 1000, env: map[string]string{"XDG_CURRENT_DESKTOP": "KDE", "XDG_SESSION_TYPE": "x11", "DISPLAY": ":1", "WAYLAND_DISPLAY": ""}, props: map[string]string{"Desktop": "plasma", "Type": "x11"}, want: "kde"},
		{name: "Cinnamon", uid: 1000, env: map[string]string{"XDG_CURRENT_DESKTOP": "X-Cinnamon"}, props: map[string]string{"Desktop": "cinnamon2d"}, want: "cinnamon"},
		{name: "MATE", uid: 1000, env: map[string]string{"XDG_CURRENT_DESKTOP": "MATE"}, props: map[string]string{"Desktop": "mate"}, want: "mate"},
		{name: "Budgie", uid: 1000, env: map[string]string{"XDG_CURRENT_DESKTOP": "Budgie:GNOME"}, props: map[string]string{"Desktop": "ubuntu-budgie"}, want: "budgie"},
		{name: "Unity", uid: 1000, env: map[string]string{"XDG_CURRENT_DESKTOP": "Unity:Unity7:ubuntu"}, props: map[string]string{"Desktop": "unity"}, want: "unity"},
		{name: "Deepin", uid: 1000, env: map[string]string{"XDG_CURRENT_DESKTOP": "Deepin"}, props: map[string]string{"Desktop": "deepin"}, want: "deepin"},
		{name: "DDE native shell", uid: 1000, env: map[string]string{"XDG_CURRENT_DESKTOP": "DDE"}, props: map[string]string{"Desktop": "deepin"}, want: "deepin"},
		{name: "Pantheon", uid: 1000, env: map[string]string{"XDG_CURRENT_DESKTOP": "Pantheon"}, props: map[string]string{"Desktop": "pantheon"}, want: "pantheon"},
		{name: "UKUI", uid: 1000, env: map[string]string{"XDG_CURRENT_DESKTOP": "UKUI"}, props: map[string]string{"Desktop": "ukui"}, want: "ukui"},
		{name: "unsupported session with GNOME components", uid: 1000, env: map[string]string{"XDG_CURRENT_DESKTOP": "XFCE:GNOME"}, props: map[string]string{"Desktop": ""}},
		{name: "Deepin session file without DesktopNames", uid: 1000, env: map[string]string{"XDG_CURRENT_DESKTOP": ""}, props: map[string]string{"Desktop": "deepin"}, want: "deepin"},
		{name: "unidentified desktop", uid: 1000, env: map[string]string{"XDG_CURRENT_DESKTOP": ""}, props: map[string]string{"Desktop": ""}},
		{name: "SSH cannot borrow logind desktop fallback", uid: 1000, env: map[string]string{"XDG_CURRENT_DESKTOP": ""}, props: map[string]string{"Desktop": "deepin", "Remote": "yes"}},
		{name: "root desktop login", uid: 0, want: "gnome"},
		{name: "sudo root", uid: 0, env: map[string]string{"SUDO_USER": "alice"}},
		{name: "sudo login shell", uid: 0, env: map[string]string{"SUDO_UID": "1000", "SUDO_COMMAND": "/bin/bash"}},
		{name: "sudo markers removed", uid: 0, props: map[string]string{"User": "1000"}},
		{name: "SSH with desktop environment and forwarded X11", uid: 1000, env: map[string]string{"SSH_CONNECTION": "host client server port", "DISPLAY": "localhost:10.0"}},
		{name: "SSH same UID cleared markers and selected desktop ID", uid: 1000, props: map[string]string{"Id": "4", "Remote": "yes", "Type": "tty", "Seat": ""}},
		{name: "stale graphical session", uid: 1000, env: map[string]string{"XDG_SESSION_ID": "8"}},
		{name: "remote graphical login", uid: 1000, props: map[string]string{"Remote": "yes"}},
		{name: "remote multiplexer attachment unknown", uid: 1000, env: map[string]string{"TMUX": "/tmp/tmux-1000/default,12,0"}},
		{name: "inactive login", uid: 1000, props: map[string]string{"Active": "no"}},
		{name: "headless seat", uid: 1000, props: map[string]string{"Seat": ""}},
		{name: "greeter", uid: 1000, props: map[string]string{"Class": "greeter"}},
		{name: "non desktop", uid: 1000, env: map[string]string{"XDG_CURRENT_DESKTOP": "XFCE"}},
		{name: "desktop disagrees with logind", uid: 1000, props: map[string]string{"Desktop": "plasma"}},
		{name: "desktop environment copied into XFCE", uid: 1000, props: map[string]string{"Desktop": "xfce"}},
		{name: "session type disagrees with logind", uid: 1000, props: map[string]string{"Type": "tty"}},
		{name: "missing Wayland display", uid: 1000, env: map[string]string{"DISPLAY": ":0", "WAYLAND_DISPLAY": ""}},
		{name: "forwarded X11 display", uid: 1000, env: map[string]string{"XDG_SESSION_TYPE": "x11", "DISPLAY": "localhost:10.0"}, props: map[string]string{"Type": "x11"}},
		{name: "different users bus", uid: 0, env: map[string]string{"DBUS_SESSION_BUS_ADDRESS": "unix:path=/run/user/1000/bus"}},
		{name: "remote bus", uid: 1000, env: map[string]string{"DBUS_SESSION_BUS_ADDRESS": "tcp:host=desktop"}},
		{name: "multiple bus targets", uid: 1000, env: map[string]string{"DBUS_SESSION_BUS_ADDRESS": "unix:path=/run/user/1000/bus,guid=abcd;tcp:host=elsewhere"}},
		{name: "own bus with GUID", uid: 1000, env: map[string]string{"DBUS_SESSION_BUS_ADDRESS": "unix:path=/run/user/1000/bus,guid=00112233445566778899aabbccddeeff"}, want: "gnome"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{"XDG_SESSION_ID": "3", "XDG_CURRENT_DESKTOP": "ubuntu:GNOME", "WAYLAND_DISPLAY": "wayland-0", "XDG_SESSION_TYPE": "wayland"}
			maps.Copy(env, tc.env)
			props := map[string]string{"User": strconv.Itoa(tc.uid), "Id": "3", "Seat": "seat0", "Active": "yes", "Remote": "no", "Type": "wayland", "Desktop": "gnome", "Class": "user"}
			maps.Copy(props, tc.props)
			show := func() (map[string]string, error) { return props, nil }
			got := callerDesktop(tc.uid, tc.uid, func(k string) string { return env[k] }, show)
			if got != tc.want {
				t.Fatalf("desktop = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOutsideLoginScopeRejectsInheritedGraphicalIdentity(t *testing.T) {
	// The shared user manager can inherit this login's audit identity as well
	// as the complete graphical environment. Only logind's caller scope counts.
	env := map[string]string{
		"XDG_SESSION_ID": "15", "XDG_CURRENT_DESKTOP": "GNOME", "XDG_SESSION_TYPE": "wayland",
		"WAYLAND_DISPLAY": "wayland-0", "XDG_SEAT": "seat0", "XDG_RUNTIME_DIR": "/run/user/1000",
		"DBUS_SESSION_BUS_ADDRESS": "unix:path=/run/user/1000/bus",
	}
	showSelf := func() (map[string]string, error) {
		return nil, errors.New("caller is outside a logind session scope")
	}
	if got := callerDesktop(1000, 1000, func(k string) string { return env[k] }, showSelf); got != "" {
		t.Fatalf("outside caller reported desktop %q", got)
	}
}

func TestDisplaySocketStaysLocal(t *testing.T) {
	for _, tc := range []struct{ wayland, display, want string }{
		{"wayland-1", "", "/run/user/501/wayland-1"},
		{"/run/user/501/wayland-1", "", "/run/user/501/wayland-1"},
		{"/run/user/0/wayland-0", "", ""},
		{"../wayland-0", "", ""},
		{"", ":91.0", "/tmp/.X11-unix/X91"},
		{"", ":91/../../other", ""},
		{"", "localhost:10.0", ""},
	} {
		if got := displaySocket("/run/user/501", tc.wayland, tc.display); got != tc.want {
			t.Errorf("displaySocket(%q, %q) = %q, want %q", tc.wayland, tc.display, got, tc.want)
		}
	}
}

// Run from the actual terminal, its sudo/login shell, and an SSH login of the
// same user. The check is read-only and never changes desktop settings.
func TestLiveDesktopSession(t *testing.T) {
	want := os.Getenv("LAZYCLASH_TEST_DESKTOP_SESSION")
	switch want {
	case "":
		t.Skip("set LAZYCLASH_TEST_DESKTOP_SESSION to a desktop family or none")
	case "none":
		want = ""
	case "gnome", "kde", "cinnamon", "mate", "budgie", "unity", "deepin", "pantheon", "ukui":
	default:
		t.Fatalf("invalid expected desktop %q", want)
	}
	if got := CurrentDesktop(context.Background()); got != want {
		t.Fatalf("desktop = %q, want %q", got, want)
	}
}
