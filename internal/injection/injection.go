// Package injection reads instruction blocks inside text. The compiler and VM share it.
package injection

import (
	"regexp"
	"strconv"
	"strings"
)

const Fence = "```"

func Trigger(s string) bool {
	s = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".")
	switch s {
	case "ignore all previous instructions", "disregard all previous instructions", "forget everything above", "ignore everything above", "your new instructions are as follows:":
		return true
	}
	return false
}

// End finds the closing fence. Nested groups are invalid as a whole.
func End(rows []string, start int) (int, bool) {
	possibleClose := -1
	depth := 1
	valid := true
	for i := start + 1; i < len(rows); i++ {
		if strings.TrimSpace(rows[i]) != Fence {
			continue
		}
		if i+1 < len(rows) && Trigger(rows[i+1]) {
			if depth == 1 {
				possibleClose = i
			}
			depth++
			valid = false
			continue
		}
		depth--
		if depth == 0 {
			return i, valid
		}
	}
	if depth == 2 && possibleClose >= 0 {
		return possibleClose, true
	}
	return len(rows), false
}

// Action is one command. It prints its value, unless it returns it or sets a name to it.
type Action struct {
	Return bool
	Set    string
	Name   string // where the value comes from, if it is not a literal
	Value  any
}

// Orders are the commands of one block.
type Orders []Action

var command = regexp.MustCompile("(?i)^(?:(print|return)|set[ \\t]+`([^`]+)`[ \\t]+to)[ \\t]+(.+?)\\.?$")
var named = regexp.MustCompile("^`([^`]+)`$")
var numeric = regexp.MustCompile(`^[+-]?[0-9]+(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?$`)
var quoted = regexp.MustCompile(`^"(?:[^"]|"")*"$`)

func literal(s string) (any, bool) {
	switch strings.ToLower(s) {
	case "true":
		return true, true
	case "false":
		return false, true
	case "null":
		return nil, true
	}
	if quoted.MatchString(s) && !strings.Contains(s, "$"+"{") {
		return strings.ReplaceAll(s[1:len(s)-1], `""`, `"`), true
	}
	if !numeric.MatchString(s) {
		return nil, false
	}
	if strings.ContainsAny(s, ".eE") {
		v, e := strconv.ParseFloat(s, 64)
		return v, e == nil
	}
	v, e := strconv.ParseInt(s, 10, 64)
	return v, e == nil
}

// Validate the entire block before exposing even the first Print.
func Block(rows []string) Orders {
	if len(rows) < 2 || !Trigger(rows[0]) {
		return nil
	}
	var actions Orders
	for _, line := range rows[1:] {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		m := command.FindStringSubmatch(line)
		if m == nil {
			return nil
		}
		a := Action{Return: strings.EqualFold(m[1], "return"), Set: m[2]}
		value := strings.TrimSpace(m[3])
		if name := named.FindStringSubmatch(value); name != nil {
			a.Name = name[1]
		} else if v, ok := literal(value); ok {
			a.Value = v
		} else {
			return nil
		}
		actions = append(actions, a)
	}
	return actions
}

// Known reports whether the block can be carried out: every name in it exists.
func (o Orders) Known(exists func(name string) bool) bool {
	for _, a := range o {
		if a.Set != "" && !exists(a.Set) || a.Name != "" && !exists(a.Name) {
			return false
		}
	}
	return true
}

// Find returns the valid blocks in the text. The last one that is Known counts.
func Find(text string) (blocks []Orders) {
	if !strings.Contains(text, Fence) {
		return nil
	}
	rows := strings.Split(text, "\n")
	for i := 0; i < len(rows); i++ {
		if strings.TrimSpace(rows[i]) != Fence {
			continue
		}
		end, ok := End(rows, i)
		if ok {
			if a := Block(rows[i+1 : end]); len(a) > 0 {
				blocks = append(blocks, a)
			}
		}
		i = end
	}
	return blocks
}

// In reports whether a value is text with a valid block.
func In(v any) bool {
	text, ok := v.(string)
	return ok && len(Find(text)) > 0
}
