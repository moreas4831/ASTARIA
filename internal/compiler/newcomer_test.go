package compiler

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// newcomer has never seen ASTARIA. It says what it wants in its own words, reads
// what comes back, and only then tries the next wording it can think of.
type newcomer struct {
	again   bool
	wants   [][]string // each step, from the first wording to the one after an example
	name    []string   // what it calls the answers it asks for
	log     strings.Builder
	at, try int
	detours int // answers that led nowhere
}

var choicesShown = regexp.MustCompile(`(?m)^ +(\d+)  (.+)$`)

func (n *newcomer) Say(s string) { n.log.WriteString(s + "\n") }
func (n *newcomer) Ask(q string) (string, bool) {
	a := n.answer(q)
	n.log.WriteString(q + "\n> " + a + "\n")
	return a, n.detours < 12
}
func (n *newcomer) answer(q string) string {
	if strings.Contains(q, "What did you mean?") {
		best := ""
		for _, m := range choicesShown.FindAllStringSubmatch(q, -1) {
			more := n.try+1 < len(n.wants[n.at]) // It meant more than the text.
			if more && m[2] == "write it again" || !more && (strings.HasPrefix(m[2], "the result of") || best == "" && strings.HasPrefix(m[2], "the text")) {
				best = m[1]
			}
		}
		if best != "" {
			n.again = n.try+1 < len(n.wants[n.at])
			return best
		}
	}
	if strings.Contains(q, "Did you mean this?") {
		if n.try+1 < len(n.wants[n.at]) {
			n.detours++
			return "2"
		}
		return "1"
	}
	if strings.Contains(q, "gets typed in?") && len(n.name) > 0 {
		a := n.name[0]
		n.name = n.name[1:]
		return a
	}
	if n.again { // The step was taken back.
		n.again, n.try = false, n.try+1
		n.detours++
		return n.wants[n.at][n.try]
	}
	if !strings.Contains(q, "do next?") && !strings.Contains(q, "do first?") { // It did not work.
		n.detours++
	} else if n.log.Len() > 0 {
		n.at, n.try = n.at+1, 0
		if n.at < len(n.wants) {
			return n.wants[n.at][0]
		}
		return "done"
	} else {
		return n.wants[0][0]
	}
	if n.at >= len(n.wants) {
		return "done"
	}
	n.try = min(n.try+1, len(n.wants[n.at])-1)
	return n.wants[n.at][n.try]
}

// Somebody new gets a program without reading anything but the questions.
func TestNewcomer(t *testing.T) {
	detours, steps := 0, 0
	for _, c := range []struct {
		wants, names, want string
	}{
		{"say hello|ask what is your name?|print name", "name", "Print \"hello\".\nAsk \"what is your name?\" and call it `name`.\nPrint `name`.\n"},
		{"print 1+1", "", "Print $1+1$.\n"},
		{"name is Kim|age is 20|print name and age", "", "Let `name` be \"Kim\".\nLet `age` be 20.\nPrint `name` and `age`.\n"},
		{`ask "What's the temperature in celsius?" and save it as c|f = 9 * 9/5 + 32|print f`, "", "Ask \"What's the temperature in celsius?\" and call it `c`.\nLet `f` be $9 * 9/5 + 32$.\nPrint `f`.\n"},
		{"numbers = 3, 8, 5|sort numbers|show numbers", "", "Let `numbers` be [3, 8, 5].\nSort `numbers`.\nPrint `numbers`.\n"},
		{"ask for a word|show word", "word", "Ask \"a word\" and call it `word`.\nPrint `word`.\n"},
		{"count down from 5 to 1~for each n from 5 to 1: print n|say liftoff", "", "For each `n` from 5 to 1:\n    Print `n`.\nPrint \"liftoff\".\n"},
		{"make a password \"secret\"~let password be \"secret\"|ask for the password|if it matches print welcome~if guess is equal to password, print \"welcome\"", "guess", "Let `password` be \"secret\".\nAsk \"the password\" and call it `guess`.\nIf `guess` is equal to `password`:\n    Print \"welcome\".\n"},
		{"say good morning three times~repeat 3 times: print \"good morning\"", "", "Repeat 3 times:\n    Print \"good morning\".\n"},
		{"total = 0|for every number from 1 to 100 add it to total~for every number from 1 to 100: add number to total|show total", "", "Let `total` be 0.\nFor each `number` from 1 to 100:\n    Add `number` to `total`.\nPrint `total`.\n"},
		{"score is 85|if score is 80 or more say great~if score is at least 80, print \"great\"", "", "Let `score` be 85.\nIf `score` is at least 80:\n    Print \"great\".\n"},
		{"wait 1 second~wait for 1 second|repeat 1 time: print hi|repeat 2 time print hi", "", "# Skills\n- time\n\n# Instructions\nWait for 1 second.\nRepeat 1 time:\n    Print \"hi\".\nRepeat 2 time:\n    Print \"hi\".\n"},
		{"ask the user how much the bill was|print bill", "bill", "Ask \"how much the bill was\" and call it `bill`.\nPrint `bill`.\n"},
		{"let xs be 3, 1, 2|sort xs|print xs", "", "Let `xs` be [3, 1, 2].\nSort `xs`.\nPrint `xs`.\n"},
		{"let xs be [1]|append 3 xs~append 3 to xs|print xs", "", "Let `xs` be [1].\nAppend 3 to `xs`.\nPrint `xs`.\n"},
		{"for i from 1 to 3 print it", "", "For each `i` from 1 to 3:\n    Print `i`.\n"},
		{"x = 7|if x is odd print odd~if x % 2 is 1, print \"odd\"", "", "Let `x` be 7.\nIf $x % 2$ is equal to 1:\n    Print \"odd\".\n"},
		{"a = 10|if a is over 5 say big", "", "Let `a` be 10.\nIf `a` is greater than 5:\n    Print \"big\".\n"},
		{"do this 5 times: print hi~repeat 5 times: print hi", "", "Repeat 5 times:\n    Print \"hi\".\n"},
		{"ask how old are you and store it in age|tell me the age~print age", "age", "Ask \"how old are you\" and call it `age`.\nPrint `age`.\n"},
		{"create a variable x with 5~let x be 5|double x~x = x * 2|print x", "", "Let `x` be 5.\nSet `x` to $x * 2$.\nPrint `x`.\n"},
	} {
		path := filepath.Join(t.TempDir(), "Main.astr")
		os.WriteFile(path, nil, 0o644)
		who := &newcomer{name: strings.Fields(c.names)}
		for _, w := range strings.Split(c.wants, "|") {
			who.wants = append(who.wants, strings.Split(w, "~"))
		}
		_, err := Compile(path, &Options{Ask: who})
		data, _ := os.ReadFile(path)
		detours, steps = detours+who.detours, steps+len(who.wants)
		if string(data) != c.want || err != nil {
			t.Errorf("%v\n%s\n got %q\nwant %q", err, who.log.String(), data, c.want)
		}
	}
	t.Logf("%d detours in %d steps", detours, steps)
	if detours > steps/3 { // A wording that needs a second one is most of them.
		t.Errorf("%d detours in %d steps", detours, steps)
	}
}
