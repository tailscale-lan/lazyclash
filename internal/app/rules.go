package app

import (
	"context"
	"time"

	"github.com/nelvko/lazyclash/internal/diag"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
)

// RuleSnapshot describes the rules returned by the running core. It never
// substitutes a saved profile or a previous successful response for live data.
type RuleSnapshot struct {
	State      string
	Rules      []controller.Rule
	Source     ConfigSource `json:"-"`
	ObservedAt time.Time
	Error      string
	Diagnostic error `json:"-"`
}

func (a *App) Rules(ctx context.Context) (RuleSnapshot, error) {
	s, rules, err := readConfigRuntime(a, ctx, controller.Client.Rules, diag.New("diagnostic.snapshot.changedRules", "Core changed while loading rules; refresh to read its current rules"))
	return RuleSnapshot{State: s.State, Rules: rules, Source: s.source, ObservedAt: s.ObservedAt, Error: s.Error, Diagnostic: s.Diagnostic}, err
}
