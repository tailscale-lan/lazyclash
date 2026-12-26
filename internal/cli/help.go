package cli

import (
	"cmp"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

type helpRow struct{ name, detail string }

func renderHelp(cmd *cobra.Command, locale i18n.Localizer) error {
	out := cmd.OutOrStdout()
	width, color := 80, false
	if tty, ok := out.(term.File); ok && term.IsTerminal(tty.Fd()) {
		if w, _, err := term.GetSize(tty.Fd()); err == nil && w > 0 {
			width = min(w, 120)
		}
		color = os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
	}
	_, err := io.WriteString(out, formatHelp(cmd, locale, width, color))
	return err
}

// Break at spaces so a flag such as --core-version stays in one piece.
// Long unspaced text (including Chinese) wraps by terminal cell width.
func wrapHelp(text string, width int) string {
	var lines []string
	for paragraph := range strings.SplitSeq(text, "\n") {
		line := ""
		for word := range strings.SplitSeq(paragraph, " ") {
			if line != "" && ansi.StringWidth(line+" "+word) > width {
				lines = append(lines, strings.TrimRight(line, " "))
				line = ""
			}
			if line != "" {
				line += " "
			}
			line += word
		}
		lines = append(lines, strings.TrimRight(line, " "))
	}
	return ansi.Hardwrap(strings.Join(lines, "\n"), width, true)
}

func formatHelp(cmd *cobra.Command, locale i18n.Localizer, width int, color bool) string {
	localizeCommandTree(cmd.Root(), locale)
	tr := locale.T
	var out strings.Builder
	heading := func(text string) string {
		if color {
			return "\x1b[1;36m" + text + "\x1b[0m"
		}
		return text
	}
	section := func(title string, rows []helpRow) {
		if len(rows) == 0 {
			return
		}
		fmt.Fprintln(&out, "\n"+heading(title))
		column := 0
		for _, row := range rows {
			column = max(column, ansi.StringWidth(row.name)+4)
		}
		for _, row := range rows {
			label := "  " + row.name
			indent := column
			if width-column < 24 {
				fmt.Fprintln(&out, wrapHelp(label, width))
				label, indent = "", 4
			}
			body := wrapHelp(row.detail, max(1, width-indent))
			fmt.Fprintln(&out, label+strings.Repeat(" ", indent-ansi.StringWidth(label))+
				strings.ReplaceAll(body, "\n", "\n"+strings.Repeat(" ", indent)))
		}
	}

	groups := map[string][]helpRow{}
	var shells []string
	for _, child := range cmd.Commands() {
		if child.Hidden || child.Deprecated != "" {
			continue
		}
		if cmd.Name() == "completion" {
			shells = append(shells, child.Name())
			continue
		}
		groups[child.GroupID] = append(groups[child.GroupID], helpRow{child.Use, child.Short})
	}
	usage := cmd.CommandPath() + strings.TrimPrefix(cmd.Use, cmd.Name())
	if len(shells) > 0 {
		usage += " <" + strings.Join(shells, "|") + ">"
	} else if cmd.HasAvailableSubCommands() {
		usage += " " + tr("cli.help.subcommand")
	}
	if cmd == cmd.Root() || cmd.Name() == "install" || cmd.Name() == "upgrade" {
		usage += " " + tr("cli.help.optionsArg")
	}
	fmt.Fprintln(&out, wrapHelp(heading(tr("cli.help.usage"))+"  "+usage, width))
	description := cmp.Or(cmd.Long, cmd.Short)
	if cmd == cmd.Root() {
		description = tr("cli.help.tui")
	}
	if description != "" {
		fmt.Fprintln(&out, wrapHelp(description, width))
	}
	if len(cmd.Aliases) > 0 {
		fmt.Fprintln(&out, tr("cli.help.aliases"), strings.Join(cmd.Aliases, ", "))
	}

	for _, group := range cmd.Groups() {
		key := "cli.help.group." + group.ID
		title := tr(key)
		if title == key {
			title = group.Title
		}
		section(title, groups[group.ID])
	}
	section(tr("cli.help.commands"), groups[""])

	var options, common, downloads []helpRow
	cmd.InheritedFlags() // Include persistent flags for both "help cmd" and "cmd -h".
	cmd.Flags().VisitAll(func(flag *pflag.Flag) {
		if flag.Hidden || flag.Deprecated != "" {
			return
		}
		name := "--" + flag.Name
		if flag.Shorthand != "" {
			name = "-" + flag.Shorthand + ", " + name
		}
		if flag.NoOptDefVal == "" {
			key := "cli.help.value." + flag.Name
			value := tr(key)
			if value == key {
				value = flag.Value.Type()
			}
			name += " <" + value + ">"
		}
		row := helpRow{name, flag.Usage}
		switch flag.Name {
		case "help", "lang", "version":
			common = append(common, row)
		case "download-method", "download-proxy", "acceleration-prefix":
			downloads = append(downloads, row)
		default:
			options = append(options, row)
		}
	})
	section(tr("cli.help.options"), append(options, common...))
	section(tr("cli.help.downloads"), downloads)
	return out.String()
}
