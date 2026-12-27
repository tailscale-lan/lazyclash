package tui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"

	"github.com/nelvko/lazyclash/internal/tui/internal/modal"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	"github.com/nelvko/lazyclash/internal/tui/theme"
	"github.com/nelvko/lazyclash/internal/tui/widget"
)

type modalTextField struct {
	id, group string
	input     *textinput.Model
	label     widget.InputLabel
}

type modalTextForm struct {
	title, note                    string
	footer                         layout.Block
	fields                         []modalTextField
	invalid, message, messageColor string
	paths                          *profiles.Completion
}

func (m *Model) textFormFields(form modalTextForm, fields widget.FieldLayout, compact bool) ([]layout.Block, int) {
	focus := m.inputFocus
	if m.form == "website-editor" {
		focus = m.focus
	}
	blocks := make([]layout.Block, len(form.fields))
	rows := 0
	for i, field := range form.fields {
		id, label := field.id, field.label
		label.Hover = m.hover
		blocks[i] = fields.Input(field.input, widget.InputOptions{
			ID: id, ClearID: id + ".clear", Compact: compact,
			ClearHovered: m.hover == id+".clear", ClearFocused: focus == id+".clear",
			Focused: field.input.Focused(), Hovered: m.hover == id, Disabled: m.busy || m.quitting,
			Invalid: form.message != "" && form.invalid == id,
		}, label)
		rows += len(blocks[i].Lines)
		if field.group != "" {
			rows++
		}
	}
	return blocks, rows
}

func (m *Model) renderTextForm(base string, width int, form modalTextForm) (string, []layout.Region) {
	inner := width - 2*widget.DialogPadding
	labels := make([]widget.InputLabel, len(form.fields))
	for i, field := range form.fields {
		labels[i] = field.label
	}
	fields := widget.NewFieldLayout(inner, widget.TextFieldWidth, m.icons(), labels...)
	// Reserve padding, the title, the footer and at least one row for errors.
	room := m.modalHeight() - 3 - len(form.footer.Lines)
	if form.message != "" {
		room--
	}
	blocks, used := m.textFormFields(form, fields, false)
	if used > room {
		blocks, used = m.textFormFields(form, fields, true)
	}
	if used > room {
		// Labels identify the fields on their own when the headings do not fit.
		for i := range form.fields {
			if form.fields[i].group != "" {
				form.fields[i].group = ""
				used--
			}
		}
	}
	if used > room && len(blocks) == 1 {
		// In a very short single-field dialog the compact label doubles as the title.
		form.title = ""
		room++
	}
	// Fill very short screens so the outline can give way to fields and
	// feedback. Keep the content centered at its normal reading width.
	surfaceWidth, top, bottom := width, 1, 1
	if used > room {
		surfaceWidth = m.width
		bottom = 0
		room++
		if used > room {
			top = 0
			room++
		}
	}
	if used > room {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	spare := room - used
	if form.message != "" {
		spare++
	}
	feedbackWidth := inner
	if form.invalid != "" {
		feedbackWidth = fields.Width
	}
	feedback := modal.Feedback(form.message, form.messageColor, feedbackWidth, spare)
	spare -= len(feedback)
	headerDivider := form.title != "" && spare > 0
	if headerDivider {
		spare--
	}
	var body layout.Block
	if form.note != "" {
		lines := strings.Split(layout.Wrap(form.note, inner), "\n")
		if len(lines) <= spare {
			for _, line := range lines {
				body.Lines = append(body.Lines, theme.Render(line, theme.Muted, modalBackground, false))
			}
			spare -= len(lines)
		}
	}
	for i, field := range form.fields {
		if i > 0 && spare > 1 && (len(blocks) == 2 || field.group != "") {
			body.Blank()
			spare--
		}
		if field.group != "" {
			body.Lines = append(body.Lines, theme.Render(field.group, theme.Accent, modalBackground, false))
		}
		body.Append(blocks[i])
		if field.id == form.invalid {
			body.Lines = append(body.Lines, fields.Below(feedback)...)
		}
	}
	if form.invalid == "" {
		body.Lines = append(body.Lines, feedback...)
	}
	if form.paths != nil && spare > 0 {
		matches := form.paths.View(fields.Width, min(8, max(1, spare-1)), m.locale)
		body.Lines = append(body.Lines, fields.Below(matches)...)
		spare -= len(matches)
	}
	bodyY := top
	if form.title != "" {
		bodyY++
	}
	if headerDivider {
		bodyY++
	}
	if spare > 0 {
		body.Blank()
	}
	y := bodyY + len(body.Lines)
	surface := m.newModalSurface(surfaceWidth, y+len(form.footer.Lines)+bottom)
	x := (surfaceWidth - inner) / 2
	if form.title != "" {
		surface.PutBlock(x, top, modal.Title(form.title, inner))
	}
	if headerDivider {
		surface.Divider(bodyY - 1)
	}
	hits := surface.PutBlock(x, bodyY, body)
	if spare > 0 {
		surface.Divider(y - 1)
	}
	hits = append(hits, surface.PutBlock(x, y, form.footer)...)
	return surface.Render(base), hits
}
