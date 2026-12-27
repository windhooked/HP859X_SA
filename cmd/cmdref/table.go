package main

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// Tables that the command interpreter uses. The firmware reaches each through a
// slot of its jump table, named in the comment.
const (
	nameTable    = 0x727CA // $a02: scripts and command records
	hashTable    = 0x8001E // $a68: where each of 32 groups of records ends
	recordTable  = 0x71682 // $a50: token and argument types of functions
	tokenTable   = 0x71D76 // $a74: address of the routine for each token
	choiceFirst  = 0x806FE // $9e4: first name of each list of choices
	choiceNames  = 0x8029E // $a4a: pointers to the names
	choiceCounts = 0x8075E // $a5c: length of each list
)

// Kinds of command, by the top four bits of a record's last word.
const (
	kindValue    = 1 // also programs, see programMark
	kindChoice   = 2
	kindFunction = 3
	kindVariable = 4

	programMark = 0xFF
)

// Command is one record of the command table.
type Command struct {
	Name     string `json:"name"`
	Record   uint32 `json:"record"`   // address of the record's name
	Status   string `json:"status"`   // documented | undocumented | dlp-internal
	Category string `json:"category"` // from the name, or from the note
	Type     string `json:"type"`     // function | program | value | choice | variable

	// Functions.
	Token     uint16   `json:"token,omitempty"`
	HandlerPC uint32   `json:"handler_pc,omitempty"`
	Kind      string   `json:"kind,omitempty"` // native | script
	Args      []string `json:"args,omitempty"`
	Result    string   `json:"result,omitempty"`

	Script string `json:"script,omitempty"` // programs, and functions that run a script

	// Values and choices: what the main parser is given.
	Number  uint16   `json:"number,omitempty"`
	Choices []string `json:"choices,omitempty"`

	Variable uint8 `json:"variable,omitempty"` // number of a system variable

	Behavior string `json:"behavior,omitempty"` // from the notes
	Verified bool   `json:"verified,omitempty"`
}

func be16(b []byte, o uint32) uint16 { return binary.BigEndian.Uint16(b[o : o+2]) }
func be32(b []byte, o uint32) uint32 { return binary.BigEndian.Uint32(b[o : o+4]) }

// readCommands decodes the command table the way the firmware searches it (ROM
// 0x320FE). A record is a name padded to even length and three words: a
// descriptor, a value, and the kind with the length of the name. The search goes
// backwards, from the last word of one record to that of the record before.
func readCommands(rom []byte) ([]Command, error) {
	var cmds []Command
	for group := uint32(0); group < 32; group++ {
		first := nameTable + 2*be32(rom, hashTable+4*group)
		at := nameTable + 2*be32(rom, hashTable+4*group+4)
		for at > first {
			last := be16(rom, at)
			length := uint32(last & 0xFFF)
			start := at - 4 - (length+1)&^1
			c := Command{Name: string(rom[start : start+length]), Record: start}
			c.decode(rom, last>>12, be16(rom, at-4), be16(rom, at-2))
			cmds = append(cmds, c)
			at -= (length + 7) &^ 1
		}
		if at != first {
			return nil, fmt.Errorf("group %d of the command table does not end where it should", group)
		}
	}
	return cmds, nil
}

func (c *Command) decode(rom []byte, kind, descriptor, value uint16) {
	high := uint8(descriptor >> 8)
	switch {
	case kind == kindFunction:
		c.Type, c.Kind = "function", "native"
		record := uint32(recordTable + int(int16(value)))
		c.Token = uint16(rom[record])<<8 | uint16(rom[record+1]) // may be at an odd address
		c.HandlerPC = be32(rom, tokenTable+4*uint32(c.Token))
		for _, t := range rom[record+2 : record+2+uint32(high&0x1F)] {
			c.Args = append(c.Args, typeName(rom, t))
		}
		if t := uint8(descriptor & 0x1F); t != 0 {
			c.Result = typeName(rom, t)
		}
		if script, ok := scriptOf(rom, c.HandlerPC); ok {
			c.Kind, c.Script = "script", script
		}
	case kind == kindValue && high == programMark:
		c.Type = "program"
		end := nameTable + 2*(uint32(value)-2)
		length := uint32(be16(rom, end+4) & 0xFFF)
		start := end - (length+1)&^1
		c.Script = string(rom[start : start+length])
	case kind == kindValue:
		c.Type, c.Number = "value", value
	case kind == kindChoice:
		c.Type = "choice"
		if value != 0xFFFF {
			c.Number = value
		}
		c.Choices = choices(rom, uint8(descriptor&0x3F))
	case kind == kindVariable:
		c.Type, c.Variable = "variable", high
	default:
		c.Type = fmt.Sprintf("unknown %d", kind)
	}
}

// choices returns one of the firmware's lists of choices.
func choices(rom []byte, list uint8) (names []string) {
	first := choiceNames + 4*uint32(be16(rom, choiceFirst+2*uint32(list)))
	for i := range uint32(rom[choiceCounts+uint32(list)]) {
		name := be32(rom, first+4*i)
		names = append(names, string(rom[name+1:name+1+uint32(rom[name])]))
	}
	return names
}

// typeName names the types of arguments and results that are understood.
func typeName(rom []byte, t uint8) string {
	if t&0xC0 == 0x40 {
		return strings.Join(choices(rom, t&0x3F), "/")
	}
	switch t {
	case 0x03:
		return "text" // or the name of a trace or variable; as a result, the routine's own reply
	case 0x16:
		return "int16"
	case 0x18:
		return "int32"
	case 0x19:
		return "real"
	case 0x1B:
		return "int64" // BCD, used for frequencies
	}
	return fmt.Sprintf("type %#02x", t)
}

// scriptOf returns the script that a routine runs, if that is all it does:
//
//	link A6,#0; move.w #length,-(A7); lea script(PC),A0; jsr $d18.w; unlk A6; rts
func scriptOf(rom []byte, pc uint32) (string, bool) {
	code := rom[pc : pc+20]
	if be32(code, 0) != 0x4E560000 || be16(code, 4) != 0x3F3C || be16(code, 8) != 0x41FA || be32(code, 12) != 0x4EB80D18 {
		return "", false
	}
	start := uint32(int64(pc) + 10 + int64(int16(be16(code, 10))))
	return strings.TrimSpace(string(rom[start : start+uint32(be16(code, 6))])), true
}
