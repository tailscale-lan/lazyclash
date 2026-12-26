// Package shortcuts defines the keys shared by the page handlers and footer.
// Each page still decides when a command is available and what it does.
package shortcuts

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// Command keeps the terminal key names and the user-facing label together.
type Command struct{ key.Binding }

func bind(label string, keys ...string) Command {
	if len(keys) == 0 {
		keys = []string{label}
	}
	return Command{key.NewBinding(key.WithKeys(keys...), key.WithHelp(label, ""))}
}

// Scene controls use capital keycaps but don't require Shift. Terminals
// can report Shift either as an uppercase character or as a modifier.
func letter(label string) Command {
	lower := strings.ToLower(label)
	return bind(label, lower, label, "shift+"+lower)
}

var (
	Activate  = bind("Enter", "enter", "space", " ")
	Back      = bind("Esc", "esc")
	Search    = bind("/")
	Next      = bind("Tab", "tab")
	Previous  = bind("Shift+Tab", "shift+tab")
	HideHints = bind("Ctrl+T", "ctrl+t")
	Quit      = bind("q")

	InstallLanguage = letter("L")
	ToggleSky       = letter("S")
	PetCat          = letter("Z")
	OpenAbout       = letter("A")
	CloseAbout      = letter("Q")
	CheckUpdate     = letter("U")

	OpenGroup = bind("o")
	TestNode  = bind("t")
	TestGroup = bind("T", "T", "shift+t")
	Locate    = bind("f")
	Sort      = bind("s")

	ConnectionView   = bind("v")
	PauseConnections = bind("p")
	ReviewConnection = bind("x")

	RuleTarget = bind("→", "right")
	ReturnRule = bind("Backspace", "backspace")
	Refresh    = bind("Ctrl+R", "ctrl+r", "g")
	Reconnect  = bind("Ctrl+R", "ctrl+r")
	PauseLogs  = bind("f")
	LogLevel   = bind("l")
	WrapLogs   = bind("v")
	Latest     = bind("End", "end")
)

func (c Command) Matches(msg tea.KeyPressMsg) bool { return key.Matches(msg, c.Binding) }

// Describe returns a copy. The same key may pause or resume without mutating
// another page's binding, or an earlier frame still being rendered.
func (c Command) Describe(text string) key.Binding {
	b := c.Binding
	label := b.Help().Key
	// A localized legend may include another way to invoke this command.
	if key, _, ok := strings.Cut(text, " "); ok && strings.HasPrefix(key, label+"/") {
		label = key
	}
	b.SetHelp(label, strings.TrimPrefix(text, label+" "))
	return b
}

// Hints is an ordered list of available actions. A disabled action need not be
// added at all. The caller can append a page-specific binding or a group of
// localized, display-only hints (for example, combined arrow-key legends).
type Hints []key.Binding

func (h *Hints) Add(command Command, description string) {
	*h = append(*h, command.Describe(description))
}

func Legend(text string) Hints {
	var h Hints
	h.Group(text)
	return h
}

func (h *Hints) Group(text string) {
	for item := range strings.SplitSeq(text, " · ") {
		label, description, _ := strings.Cut(strings.TrimSpace(item), " ")
		if label == "" {
			continue
		}
		// Keep the primary command's bindings for compact labels like
		// Enter/Space. A standalone slash remains the search command.
		if primary, _, paired := strings.Cut(label, "/"); paired && primary != "" {
			switch primary {
			case Activate.Help().Key, Back.Help().Key, Next.Help().Key:
				label, description = primary, strings.TrimSpace(item)
			}
		}
		switch label {
		case Activate.Help().Key:
			h.Add(Activate, description)
		case Search.Help().Key:
			h.Add(Search, description)
		case Back.Help().Key:
			h.Add(Back, description)
		case Next.Help().Key:
			h.Add(Next, description)
		default:
			*h = append(*h, bind(label).Describe(description))
		}
	}
}

func (h Hints) String() string {
	items := make([]string, 0, len(h))
	for _, b := range h {
		if b.Enabled() {
			items = append(items, strings.TrimSpace(b.Help().Key+" "+b.Help().Desc))
		}
	}
	return strings.Join(items, " · ")
}
