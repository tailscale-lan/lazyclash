package sleepcat

import (
	"fmt"

	"charm.land/lipgloss/v2"
)

// FadeSteps is the opacity scale for colour blends.
const FadeSteps = 16

// Background also colours the margins and footer of the standalone page.
func (o Options) Background() string {
	return [...]string{
		"#070b1c", "#171937", "#2c204a", "#412955", "#5e3a60", "#855471",
		"#b78291", "#deb6ae", "#f5d9cf", "#f1eced", "#eff6ff",
	}[o.Daylight()]
}

func mix(from, to string, amount int) string {
	if amount <= 0 || from == to {
		return from
	}
	if amount >= FadeSteps {
		return to
	}
	r, g, b, _ := lipgloss.Color(from).RGBA()
	tr, tg, tb, _ := lipgloss.Color(to).RGBA()
	channel := func(a, b uint32) int {
		return (int(a>>8)*(FadeSteps-amount) + int(b>>8)*amount + FadeSteps/2) / FadeSteps
	}
	return fmt.Sprintf("#%02x%02x%02x", channel(r, tr), channel(g, tg), channel(b, tb))
}
