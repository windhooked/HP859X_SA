// Command cmdref generates the HP 859x command reference from the Rev L ROM. It
// reads the command table the way the firmware does (table.go), finds the routine
// or script behind each command, and adds what is known about it from the notes.
//
// Outputs:
//
//	docs/COMMAND_REFERENCE.md     table for people
//	docs/command_reference.json   the same for programs, with complete scripts
//
// A note in docs/command_notes.json names the routine it was written from and is
// used only if the command runs that routine. Most of the notes there describe
// other routines: they were written in July 2026 from wrong addresses. Notes in
// docs/command_notes_empirical.json come from tests on the real instrument, apply
// to the name and take precedence.
//
// Usage:  make cmdref
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/windhooked/HP859X_SA/pkg/emu/romloader"
)

//go:embed documented.txt
var documentedTxt string

// Note is one entry of the notes files.
type Note struct {
	HandlerPC string `json:"handler_pc,omitempty"` // the routine described, or "" if none was known
	Behavior  string `json:"behavior"`
	Category  string `json:"category,omitempty"`
	Verified  bool   `json:"verified,omitempty"`
}

func (n Note) appliesTo(c Command) bool {
	pc, err := strconv.ParseUint(n.HandlerPC, 0, 32)
	return err == nil && c.HandlerPC != 0 && uint32(pc) == c.HandlerPC
}

func readNotes(path string) (map[string]Note, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	notes := map[string]Note{}
	if err := json.Unmarshal(data, &notes); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return notes, nil
}

func validName(s string) bool {
	if len(s) < 2 || len(s) > 12 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_'
		if !ok {
			return false
		}
	}
	return true
}

// category assigns a keyword bucket from the command name (refined by notes).
func category(name string) string {
	n := name
	switch {
	case strings.HasPrefix(n, "__"):
		return "dlp-internal"
	case strings.HasPrefix(n, "CAL") || strings.Contains(n, "MXR") || strings.Contains(n, "FLTDATA") ||
		strings.Contains(n, "YTF") || strings.Contains(n, "TWEAK") || strings.Contains(n, "OFST") ||
		n == "FACTSET" || strings.Contains(n, "AMPCOR") || strings.Contains(n, "CORREK") || strings.Contains(n, "KFACT"):
		return "cal/factory"
	case strings.Contains(n, "DAC") || strings.Contains(n, "ADC"):
		return "dac/adc"
	case strings.HasPrefix(n, "DD"):
		return "data-direct"
	case strings.Contains(n, "PLL") || strings.Contains(n, "LOCK") || strings.HasPrefix(n, "HN") ||
		strings.Contains(n, "PHASE") || n == "SETPLL" || n == "SYNCMODE" || n == "EXTOED":
		return "synth/pll"
	case strings.Contains(n, "STAT") || n == "SHOWOPT" || strings.HasPrefix(n, "PWRUP") ||
		n == "FORCECNT" || n == "GSTAT" || strings.Contains(n, "CNTL") || n == "IDNUM":
		return "diag/status"
	case strings.HasPrefix(n, "MK") || strings.HasPrefix(n, "ZMK"):
		return "marker"
	case strings.HasPrefix(n, "LIM"):
		return "limit-line"
	case strings.HasPrefix(n, "WIN"):
		return "window"
	case strings.HasPrefix(n, "TR") || strings.HasPrefix(n, "TRA") || strings.Contains(n, "TRACE"):
		return "trace"
	case strings.HasPrefix(n, "K") && len(n) <= 3:
		return "softkey"
	case strings.Contains(n, "TV") || strings.Contains(n, "CATV") || strings.Contains(n, "DOCAT"):
		return "tv/catv"
	case strings.Contains(n, "RD") || strings.Contains(n, "WR") || n == "BADDR" || strings.HasPrefix(n, "STOR") || n == "MOV":
		return "read/write"
	default:
		return "other"
	}
}

func main() {
	outdir := flag.String("outdir", "docs", "output directory for the reference files")
	romdir := flag.String("romdir", romloader.DefaultDir(), "ROM source directory")
	notesPath := flag.String("notes", "docs/command_notes.json", "notes from the disassembly")
	benchPath := flag.String("empirical", "docs/command_notes_empirical.json", "notes from the real instrument")
	flag.Parse()
	if err := run(*romdir, *notesPath, *benchPath, *outdir); err != nil {
		fmt.Fprintln(os.Stderr, "cmdref:", err)
		os.Exit(1)
	}
}

func run(romdir, notesPath, benchPath, outdir string) error {
	rom, err := romloader.LoadDir(romdir)
	if err != nil {
		return err
	}
	notes, err := readNotes(notesPath)
	if err != nil {
		return err
	}
	bench, err := readNotes(benchPath)
	if err != nil {
		return err
	}
	documented := map[string]bool{}
	for _, line := range strings.Split(documentedTxt, "\n") {
		if name := strings.TrimSpace(line); name != "" && name[0] != '#' {
			documented[name] = true
		}
	}

	cmds, err := readCommands(rom)
	if err != nil {
		return err
	}
	for i := range cmds {
		c := &cmds[i]
		c.Status = "undocumented"
		if strings.HasPrefix(c.Name, "__") {
			c.Status = "dlp-internal"
		} else if documented[c.Name] {
			c.Status = "documented"
		}
		c.Category = category(c.Name)
		note, ok := bench[c.Name]
		if !ok {
			if note, ok = notes[c.Name]; !ok || !note.appliesTo(*c) {
				continue
			}
		}
		c.Behavior, c.Verified = note.Behavior, note.Verified
		if note.Category != "" {
			c.Category = note.Category
		}
	}
	sort.Slice(cmds, func(i, j int) bool { return cmds[i].Name < cmds[j].Name })

	if err := os.MkdirAll(outdir, 0o755); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(outdir, "command_reference.json"), cmds); err != nil {
		return err
	}
	if err := writeMarkdown(filepath.Join(outdir, "COMMAND_REFERENCE.md"), cmds); err != nil {
		return err
	}
	fmt.Printf("%d commands, %d with a note: %s/COMMAND_REFERENCE.md and command_reference.json\n",
		len(cmds), count(cmds, func(c Command) bool { return c.Behavior != "" }), outdir)
	return nil
}

func count(cmds []Command, is func(Command) bool) (n int) {
	for _, c := range cmds {
		if is(c) {
			n++
		}
	}
	return n
}

func writeJSON(path string, cmds []Command) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(cmds); err != nil {
		return err
	}
	return os.WriteFile(path, b.Bytes(), 0o644)
}

func mdEsc(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	// Collapse any control characters (newlines, stray bytes) to spaces so a
	// note can never break the Markdown table row.
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7F {
			return ' '
		}
		return r
	}, s)
	return s
}

func writeMarkdown(path string, cmds []Command) error {
	status := func(s string) int { return count(cmds, func(c Command) bool { return c.Status == s }) }
	kind := func(s string) int { return count(cmds, func(c Command) bool { return c.Type == s }) }
	var b strings.Builder
	fmt.Fprintf(&b, `# HP 859x command reference, from the firmware

Generated by [cmd/cmdref](../cmd/cmdref/main.go) from the Rev L ROM; run `+"`make cmdref`"+` to regenerate it.
Complete scripts and lists of choices are in [command_reference.json](command_reference.json).

**%d commands:** %d are in the HP 8590 E-series Programmer's Guide (documented), %d are not (undocumented), and
%d start with `+"`__`"+` and belong to the firmware's own scripts (dlp-internal). The guide's other commands are not in
this table: the parser handles most two-letter commands, such as `+"`CF`, `SP` and `IP`"+`, separately, and scripts define
others as variables, such as `+"`ACPBW`"+`.

> **Corrected 2026-12-27.** Earlier versions of this table gave a wrong routine for every command, because the
> lookup rule was wrong. They also had 38 names that do not exist and lacked 97 that do. The descriptions
> written from those routines are gone from the table. In [command_notes.json](command_notes.json) each still
> names the routine it describes, which is not the one the command runs.

| Type | Commands | What it is |
|---|---|---|
| function | %d | Runs a routine. **native**: compiled code. **script**: only runs a script |
| program | %d | A stored script |
| value | %d | A setting or action that the main parser handles, under the number given |
| choice | %d | A setting with a list of choices |
| variable | %d | A system variable, by number |

**How the firmware finds a command.** The search at `+"`0x320FE`"+` picks one of 32 groups (`+"`0x8001E`"+`) from the
letters of the name and goes through its records backwards. A record is the name, padded to even length, and three
words: a descriptor, a value, and the type (top 4 bits) with the length of the name. For a function the value is an
offset from `+"`0x71682`"+`. The two bytes there are the token, followed by the types of the arguments. The routine's
address is long word number *token* of the table at `+"`0x71D76`"+`, and `+"`0x34C94`"+` calls it.

Arguments of type *text* include names of traces and variables. A type given as a number is not understood yet.

A ✓ marks what was tested, on the real instrument or in the emulator.

`, len(cmds), status("documented"), status("undocumented"), status("dlp-internal"),
		kind("function"), kind("program"), kind("value"), kind("choice"), kind("variable"))

	byCat := map[string][]string{}
	for _, c := range cmds {
		byCat[c.Category] = append(byCat[c.Category], c.Name)
	}
	var cats []string
	for k := range byCat {
		cats = append(cats, k)
	}
	sort.Strings(cats)
	fmt.Fprintf(&b, "## Categories\n\nFrom the names, so only a guide.\n\n")
	for _, k := range cats {
		fmt.Fprintf(&b, "- **%s** (%d): %s\n", k, len(byCat[k]), strings.Join(byCat[k], " "))
	}

	fmt.Fprintf(&b, "\n## All commands\n\n")
	fmt.Fprintf(&b, "| Command | Status | Type | Routine | Arguments → result | Description, script or choices |\n")
	fmt.Fprintf(&b, "|---|---|---|---|---|---|\n")
	for _, c := range cmds {
		kind, routine := c.Type, "—"
		if c.Type == "function" {
			kind, routine = c.Kind, fmt.Sprintf("0x%05X", c.HandlerPC)
		}
		args := mdEsc(trunc(strings.Join(c.Args, ", "), 80))
		if c.Result != "" {
			args = strings.TrimSpace(args + " → " + c.Result)
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s | %s |\n", c.Name, c.Status, kind, routine, args, detail(c))
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func detail(c Command) string {
	switch {
	case c.Behavior != "" && c.Verified:
		return "✓ " + mdEsc(trunc(c.Behavior, 300))
	case c.Behavior != "":
		return mdEsc(trunc(c.Behavior, 300))
	case c.Script != "":
		return "`" + mdEsc(trunc(strings.ReplaceAll(c.Script, "`", "'"), 120)) + "`"
	case c.Choices != nil:
		return mdEsc(trunc(strings.Join(c.Choices, ", "), 120))
	case c.Type == "variable":
		return fmt.Sprintf("variable %d", c.Variable)
	case c.Type == "value":
		return fmt.Sprintf("number 0x%02X", c.Number)
	}
	return ""
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
