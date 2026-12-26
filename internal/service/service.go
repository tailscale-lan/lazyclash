// Package service manages user and system instances through systemd or the built-in supervisor.
package service

import (
	"context"
	"os"
	"regexp"
	"time"
)

var namePattern = regexp.MustCompile(`^lazyclash-[A-Za-z0-9-]+$`)

// ValidName is shared by both service backends and the app constructor.
func ValidName(name string) bool { return namePattern.MatchString(name) }

type Scope string

const (
	User   Scope = "user"
	System Scope = "system"
)

func CurrentScope() Scope {
	if os.Geteuid() == 0 {
		return System
	}
	return User
}

type Status struct {
	Scope         Scope `json:"scope"`
	Active        bool
	State         string
	SubState      string
	Result        string
	ExitCode      int
	Restarts      uint64
	Enabled       bool
	EnableState   string
	Linger        bool
	LingerKnown   bool
	PID           int
	SupervisorPID int `json:"supervisor_pid,omitempty"`
	// StartTimestampMonotonic identifies the current core process in
	// microseconds since boot. StartedAt anchors uptime to the local clock.
	StartTimestampMonotonic uint64    `json:"-"`
	StartedAt               time.Time `json:"-"`
}

// Managed operations use a single registration from verification
// through dispatch.
type Managed interface {
	Install(context.Context, string, string, string) error
	Verify(context.Context, string, string, string) error
	RemoveOwned(context.Context, string, string, string) error
	RemoveRegistered(context.Context, string, string, string, Registration) error
	Action(context.Context, string) error
}
