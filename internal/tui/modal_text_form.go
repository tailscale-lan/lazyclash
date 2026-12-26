package tui

import (
	"charm.land/bubbles/v2/textinput"

	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type modalTextField struct {
	id    string
	input *textinput.Model
	label layout.Block
	below string
}

func (m *Model) newModalTextField(id string, input *textinput.Model, name, rule, help string, width int) modalTextField {
	label, below := m.modalFieldLabel(id, name, rule, help, width)
	return modalTextField{id, input, label, below}
}

func (m *Model) modalFieldLabel(id, name, rule, help string, width int) (layout.Block, string) {
	label := layout.Block{Lines: []string{name}}
	if help != "" {
		label = m.icons().TooltipLabel(layout.Tooltip{Owner: id, Text: help}, name, modalBackground, width, m.hover, false, true)
	}
	if rule == "" {
		return label, ""
	}
	line, below := modal.FieldRule(label.Lines[0], rule, width)
	label.Lines[0] = line
	return label, below
}

type modalTextForm struct {
	title, footer                  layout.Block
	fields                         []modalTextField
	invalid, message, messageColor string
	paths                          *profiles.Completion
}

func (m *Model) renderTextForm(base string, width int, form modalTextForm) (string, []layout.Region) {
	available, inner := m.modalHeight(), width-2*widget.DialogPadding
	fields, footer, invalid := form.fields, form.footer, form.invalid
	// Top padding, heading, compact inputs, actions and bottom padding.
	spare := available - 3 - len(footer.Lines) - len(fields)
	for i, field := range fields {
		spare -= len(field.label.Lines)
		if field.id == invalid && form.message != "" {
			fields[i].below = ""
		} else if field.below != "" {
			spare--
		}
	}
	// A save failure belongs above the actions. On the shortest terminals
	// let it take the place of a secondary rule before hiding the form.
	if form.message != "" && spare == 0 && fields[0].below != "" {
		fields[0].below = ""
		spare++
	}
	if spare < 0 || spare == 0 && form.message != "" {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	feedback := modal.Feedback(form.message, form.messageColor, inner, spare)
	spare -= len(feedback)
	headerDivider := spare > 0
	if headerDivider {
		spare--
	}
	compact := spare < 2*len(fields)
	if !compact {
		spare -= 2 * len(fields)
	}
	var body layout.Block
	for i, field := range fields {
		if i > 0 && spare > 1 {
			body.Blank()
			spare--
		}
		body.Append(field.label)
		failed := form.message != "" && field.id == invalid
		body.Append(m.textFormField(field.id, field.input, inner, compact, failed))
		if field.below != "" {
			body.Lines = append(body.Lines, field.below)
		}
		if failed {
			body.Lines = append(body.Lines, feedback...)
		}
	}
	if invalid == "" {
		body.Lines = append(body.Lines, feedback...)
	}
	if form.paths != nil && spare > 0 {
		matches := form.paths.View(inner, min(8, max(1, spare-1)), m.locale)
		body.Lines = append(body.Lines, matches...)
		spare -= len(matches)
	}
	bodyY := 2
	if headerDivider {
		bodyY++
	}
	if spare > 0 {
		body.Blank()
	}
	y := bodyY + len(body.Lines)
	surface := m.newModalSurface(width, y+len(footer.Lines)+1)
	hits := surface.PutBlock(widget.DialogPadding, 1, form.title)
	if headerDivider {
		surface.Divider(2)
	}
	hits = append(hits, surface.PutBlock(widget.DialogPadding, bodyY, body)...)
	if spare > 0 {
		surface.Divider(y - 1)
	}
	hits = append(hits, surface.PutBlock(widget.DialogPadding, y, footer)...)
	return surface.Render(base), hits
}
