package main

import (
	"slices"
	"testing"

	"github.com/windhooked/HP859X_SA/pkg/emu/romloader"
)

// The addresses are those the running firmware reads from its token table when it
// is sent the command.
func TestReadCommands(t *testing.T) {
	rom, err := romloader.LoadDir("../../hp8593a_eeproms")
	if err != nil {
		t.Skip(err)
	}
	cmds, err := readCommands(rom)
	if err != nil {
		t.Fatal(err)
	}
	if len(cmds) != 853 {
		t.Errorf("%d commands, want 853", len(cmds))
	}
	byName := map[string]Command{}
	for _, c := range cmds {
		if !validName(c.Name) {
			t.Errorf("bad name %q", c.Name)
		}
		if c.Type == "function" && (c.HandlerPC < 0x1000 || c.HandlerPC >= uint32(len(rom)) || c.HandlerPC&1 != 0) {
			t.Errorf("%s: routine at %#x", c.Name, c.HandlerPC)
		}
		byName[c.Name] = c
	}
	if len(byName) != len(cmds) {
		t.Errorf("only %d names differ", len(byName))
	}

	for name, want := range map[string]uint32{
		"IDNUM": 0x19700, "STB": 0x7014, "GSTAT": 0x2F37C, "SER": 0x3D44E, "REV": 0x3FB5C, "MKPK": 0x41498,
		"TITLE": 0x17572, "CLS": 0x6FE6, "MOV": 0x40642, "SMOOTH": 0x3EC9A, "MEASOFF": 0x67206, "HAVE": 0x27B88,
		"MRD": 0x3D2C8, "MBRD": 0x3D3B0, "CALMXRDATA": 0x497C0, "INITMXRDATA": 0x49846, "__VCOM": 0x5FBDE,
	} {
		if got := byName[name].HandlerPC; got != want {
			t.Errorf("%s: routine at %#x, want %#x", name, got, want)
		}
	}
	if c := byName["MWR"]; !slices.Equal(c.Args, []string{"int32", "int16"}) || c.Result != "" {
		t.Errorf("MWR takes %v and returns %q", c.Args, c.Result)
	}
	if c := byName["RDDBL"]; !slices.Equal(c.Args, []string{"int32"}) || c.Result != "int32" {
		t.Errorf("RDDBL takes %v and returns %q", c.Args, c.Result)
	}
	if c := byName["COUPLE"]; c.Type != "choice" || !slices.Equal(c.Choices, []string{"DC", "AC"}) {
		t.Errorf("COUPLE: %+v", c)
	}
	if c := byName["WARNP"]; c.Type != "program" || c.Script != "AMSG@PASSCODE NEEDED@;" {
		t.Errorf("WARNP: %+v", c)
	}
	if c := byName["ACP"]; c.Kind != "script" || c.Script == "" {
		t.Errorf("ACP: %+v", c)
	}
	if c := byName["USTATE"]; c.Type != "variable" || c.Variable != 12 {
		t.Errorf("USTATE: %+v", c)
	}
	if c := byName["CONTS"]; c.Type != "value" || c.Number != 0x74 {
		t.Errorf("CONTS: %+v", c)
	}
}

// A note belongs to the routine it was written from, not to the name alone.
func TestNotesApply(t *testing.T) {
	cmd := Command{Name: "MRD", Type: "function", HandlerPC: 0x3D2C8}
	for pc, want := range map[string]bool{"0x03D2C8": true, "0x0348D2": false, "": false} {
		if got := (Note{HandlerPC: pc}).appliesTo(cmd); got != want {
			t.Errorf("note on routine %q applies: %v", pc, got)
		}
	}
}
