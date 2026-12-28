package compiler

import (
	"maps"
	"slices"
	"strings"

	bc "astaria/internal/bytecode"
)

// A sentence of the language. The parser reads statements with this list, and
// the conversation takes its questions and examples from it, so a sentence that
// is added here can be read and asked about.
//
//	word         a fixed word or mark
//	[ … ]        can be left out
//	( … | … )    one of these; the last one when no other fits
//	( … || … )   the same, when it matters which one it is
//	{KIND ask}   a place to fill, and the question when it is empty; ~ is the
//	             name that came before it
//	/            the words before it are enough to recognize the sentence
type sentence struct {
	form  string
	build func(s *statement, m *match)
	when  func(c *cursor) bool

	parts []part
	leads [][]string
}

func kind(k string) func(*statement, *match) {
	return func(s *statement, m *match) { s.kind, s.args = k, m.values }
}
func change(k string) func(*statement, *match) {
	return func(s *statement, m *match) { s.kind, s.args, s.targets = k, m.values, m.targets }
}
func named(k string) func(*statement, *match) {
	return func(s *statement, m *match) { s.kind, s.args, s.name = k, m.values, m.name(0) }
}

var statements = sentences(
	sentence{form: "If {CONDITION If what?} (, {STATEMENT} | :)", build: func(s *statement, m *match) {
		s.kind, s.args = "if", m.values
		if m.inner != nil {
			s.body = []*statement{m.inner}
		}
	}},
	sentence{form: "For (each | every) {NAME What should I call each item?} (from {NUMBER From what?} to {NUMBER To what?} [in steps of {NUMBER In steps of what?}] | [and {NAME What should I call the second one?}] in {ITEMS In what?}) :", build: func(s *statement, m *match) {
		s.kind, s.args, s.name, s.other = "for", m.values, m.name(0), m.name(1)
		if s.other != "" && s.other == s.name {
			fail(s.pos, "duplicate iteration variable")
		}
	}},
	sentence{form: "Depending on {VALUE Depending on what?} :", build: kind("match")},
	sentence{form: "With {FORMULA With what?} as {NAME As what?} :", build: named("with")},
	sentence{form: "Repeat until {CONDITION Repeat until what?} :", build: func(s *statement, m *match) {
		s.kind, s.args = "while", []*expr{node(s.pos, "not", m.values[0])}
	}},
	sentence{form: "Repeat / [the following] {NUMBER How many times should I repeat it?} (time | times) :", build: kind("repeat")},
	sentence{form: "While {CONDITION While what?} :", build: kind("while")},
	sentence{form: "Try / [the following] :", build: kind("try")},
	sentence{form: "Let {NAME Which variable should I set?} [: {TYPE What type should ~ be?}] be " + newValue("What is ~?"), build: func(s *statement, m *match) {
		s.kind, s.name, s.args = "let", m.name(0), m.values
		if len(m.types) > 0 {
			s.other = m.types[0]
		}
		m.block(s)
	}},
	sentence{form: "Set {TARGETS Set what?} to " + newValue("Set it to what?"), build: func(s *statement, m *match) {
		s.kind, s.targets, s.args = "set", m.targets, m.values
		m.block(s)
	}},
	sentence{form: "Define {NAME What is the constant called?} as a constant {VALUE What is ~?}", build: named("constant")},
	sentence{form: "Append {VALUE Append what?} to {LIST To what?}", build: change("append")},
	sentence{form: "Remove {ITEM Remove what?}", build: func(s *statement, m *match) {
		s.kind, s.targets, s.args = "remove", m.targets, []*expr{literal(s.pos, nil)}
	}},
	sentence{form: "Add {VALUE Add what?} to {TALLY To what?}", build: change("add")},
	sentence{form: "Subtract {VALUE Subtract what?} from {TALLY From what?}", build: change("subtract")},
	sentence{form: "Sort {LIST Sort what?} [in (ascending || descending) order]", build: func(s *statement, m *match) {
		s.kind, s.targets, s.args = "sort", m.targets, []*expr{literal(s.pos, nil)}
		if m.said("descending") {
			s.kind = "sortDescending"
		}
	}},
	sentence{form: "Ask {VALUE What should I ask?} and call it {NAME What should I call what gets typed in?}", build: func(s *statement, m *match) {
		// The answer is an ordinary declaration, so Let's scope rules apply.
		s.kind, s.name, s.args = "let", m.name(0), []*expr{node(s.pos, "ask", m.values[0])}
	}},
	sentence{form: "Start {CALL Start what?} [in the background] as {NAME What should I call that task?}", build: func(s *statement, m *match) {
		s.kind, s.name, s.args = "let", m.name(0), m.values
		if x := s.args[0]; x.op == "call" {
			x.op = "spawn"
		}
	}},
	sentence{form: "Cancel {JOB Cancel what?}", build: func(s *statement, m *match) { s.kind, s.name = "cancel", m.values[0].name }},
	sentence{form: "Wait for any of {ALL Wait for what?}", build: func(s *statement, m *match) { s.kind, s.args, s.other = "wait", m.values, "any" }},
	sentence{form: "Wait for all of {ALL Wait for what?}", build: kind("wait")},
	sentence{form: "Wait for {NUMBER How long should I wait?} ((second | seconds) || (millisecond | milliseconds))", when: timed, build: func(s *statement, m *match) {
		s.kind, s.args = "sleep", m.values
		if m.said("second") || m.said("seconds") {
			s.args = []*expr{node(s.pos, "*", m.values[0], literal(s.pos, int64(1000)))}
		}
	}},
	sentence{form: "Wait for {JOB Wait for what?} [to finish]", when: func(c *cursor) bool {
		return len(c.t) == 3 || len(c.t) > 4 && asciiEqual(c.t[3].word, "to") && asciiEqual(c.t[4].word, "finish")
	}, build: kind("wait")},
	sentence{form: "Wait for {JOBS Wait for what?} to finish", build: func(s *statement, m *match) {
		s.kind, s.args = "wait", m.values
		if m.said("or") {
			s.other = "any"
		}
	}},
	sentence{form: "(Stop | Exit) the loop", build: kind("break")},
	sentence{form: "(Skip | Continue) to the next iteration", build: kind("continue")},
	sentence{form: "(Print | Display) {OUTPUT What should I print?} [separated by {VALUE Separated by what?}] [without a newline] [to / (stderr || stdout)]", build: func(s *statement, m *match) {
		s.kind, s.args = "print", m.values
		s.spec = bc.PrintSpec{Separator: m.said("separated"), NoLF: m.said("newline"), Stderr: m.said("stderr")}
	}},
	sentence{form: "Return [{VALUES Return what?}]", build: func(s *statement, m *match) {
		s.kind, s.args = "return", m.values
		if len(s.args) > 1 {
			s.args = []*expr{node(s.pos, "tuple", s.args...)}
		}
	}},
	sentence{form: "(Perform | Run) {CALL Perform what?}", build: kind("perform")},
	sentence{form: "Raise the [same] error again", build: kind("reraise")},
	sentence{form: "Reraise", build: kind("reraise")},
	sentence{form: "Raise {ERROR Which error should I raise?} [with {VALUE What should the message be?}]", build: raise},
	sentence{form: "Fail / with {ERROR Which error should I raise?} [because {VALUE What should the message be?}]", build: raise},
	sentence{form: "(End | Exit) the program [with exit code {NUMBER What should the exit code be?}]", build: func(s *statement, m *match) {
		s.kind, s.args = "halt", m.values
		if len(s.args) == 0 {
			s.args = []*expr{literal(s.pos, int64(0))}
		}
	}},
)

// What Let and Set can give a name.
func newValue(ask string) string {
	return "(the results of running these tasks concurrently : | the results of the following concurrent tasks : | (a | an) {STRUCT Which struct is it?} [with the following fields] : | {VALUE " + ask + "})"
}

func raise(s *statement, m *match) { s.kind, s.name, s.args = "raise", m.types[0], m.values }

func timed(c *cursor) bool {
	return len(c.t) < 3 || c.t[2].kind != "id" && c.t[2].kind != "word" || len(c.t) > 3 && slices.Contains([]string{"second", "seconds", "millisecond", "milliseconds"}, strings.ToLower(c.t[3].word))
}

// Sentences that declare something for the whole file.
var (
	tasks   = sentences(sentence{form: "Task : {TITLE What is the task called?}"})
	givens  = sentences(sentence{form: "Given {GIVEN What is the input called?} (, {STATEMENT} | :)"})
	structs = sentences(
		sentence{form: "Struct : {TITLE What is the struct called?}"},
		sentence{form: "Define a struct named {TITLE What is the struct called?} with the following fields :"},
	)
	enums = sentences(
		sentence{form: "Enum : {TITLE What is the enum called?}"},
		sentence{form: "Define an enum named {TITLE What is the enum called?} with the following values :"},
	)
	errorBlocks = sentences(sentence{form: "Error : {TITLE What is the error called?}"})
	errorLines  = sentences(
		sentence{form: "Define {TITLE What is the error called?} as an error", when: after("as", "an", "error")},
		sentence{form: "Define {TITLE What is the error called?} as a type of {ERROR Which error is that a type of?}", when: after("as", "a", "type", "of")},
	)
)

// The two ways to declare an error.
var errorForms = slices.Concat(errorBlocks, errorLines)

// after looks past the name that follows the first word.
func after(words ...string) func(*cursor) bool {
	return func(c *cursor) bool {
		probe := *c
		probe.t = c.t[min(2, len(c.t)):]
		return probe.peek(words)
	}
}

// Sentences that go on with an earlier block.
var (
	otherwise = sentences(sentence{form: "Otherwise / (: | , if {CONDITION Otherwise, if what?} (, {NOTHING} | :))"})

	cleanups  = sentences(sentence{form: "(Finally | In any case | Regardless of the outcome) :"})
	successes = sentences(sentence{form: "(Else | If no errors occur | If successful | On success) :"})
	handlers  = sentences(
		sentence{form: "If an error occurs / [, call it {NAME What should I call the error?}] :"},
		sentence{form: "If (an | a) {ERRORS Which error is this for?} occurs [, call it {NAME What should I call the error?}] :", when: func(c *cursor) bool {
			for _, t := range c.t {
				if asciiEqual(t.word, "occurs") {
					return true
				}
			}
			return false
		}},
		sentence{form: "Catch / (: | {NAME What should I call the error?} : | {ERRORS Which error is this for?} [as {NAME What should I call the error?}] :)"},
	)
)

// What a Try can go on with.
var attempts = slices.Concat(cleanups, successes, handlers)

// Rows that belong under one kind of header.
var (
	cases       = sentences(sentence{form: "Otherwise / : [{STEP}]"}, sentence{form: "{VALUE Which value is this case for?} : [{STEP}]"})
	bans        = sentences(prohibitions()...)
	guards      = slices.Concat(sentences(sentence{form: "Do not change {KEPT What should the task never change?}"}), bans)
	jobs        = sentences(sentence{form: "(Run | Perform) {CALL Perform what?}"})
	assignments = sentences(sentence{form: "{NAME What is the field called?} : {VALUE What is ~?}"})
	checks      = sentences(sentence{form: "{CONDITION What must be true?}"})
	inputRows   = sentences(sentence{form: "Inputs : {INPUTS What is the input called?}"})
	fields      = sentences(sentence{form: "{NAME What is the field called?} [: {TYPE What type should ~ be?}] [, defaulting to {VALUE What should the default for ~ be?}]"})
	results     = sentences(sentence{form: "Return (an | a) {TYPE What type should the result have?} [with the following fields :]"})
	outputs     = sentences(sentence{form: "{NAME What is the field called?} : {TYPE What type should ~ be?}"})
)

// prohibitions are the guardrails that a whole file can have as well.
func prohibitions() (list []sentence) {
	for _, words := range slices.Sorted(maps.Keys(bc.Guards)) {
		list = append(list, sentence{form: upper(words)})
	}
	return list
}

// How a condition looks at its subject. The words follow "is" or "must be".
type check struct {
	words   string
	each    []string // the words one by one
	op      string
	val     any
	values  int  // how many values follow
	formula bool // also inside $…$
	never   bool // not after "not"
}

var states = splitWords([]check{
	{words: "non-empty", op: "non-empty", never: true},
	{words: "in", op: "in", values: 1},
	{words: "one of", op: "oneOf", values: 1},
	{words: "empty", op: "empty", formula: true},
	{words: "blank", op: "blank", formula: true},
	{words: "null", op: "==", formula: true},
	{words: "true", op: "bool", formula: true},
	{words: "false", op: "not", formula: true},
	{words: "divisible by", op: "%", values: 1, formula: true},
	{words: "positive", op: ">", val: int64(0)},
	{words: "negative", op: "<", val: int64(0)},
	{words: "equal to", op: "==", values: 1},
	{words: "exactly", op: "==", values: 1},
	{words: "at least", op: ">=", values: 1},
	{words: "greater than or equal to", op: ">=", values: 1},
	{words: "no less than", op: ">=", values: 1, never: true},
	{words: "at most", op: "<=", values: 1},
	{words: "less than or equal to", op: "<=", values: 1},
	{words: "no more than", op: "<=", values: 1, never: true},
	{words: "greater than", op: ">", values: 1},
	{words: "more than", op: ">", values: 1},
	{words: "above", op: ">", values: 1},
	{words: "less than", op: "<", values: 1},
	{words: "below", op: "<", values: 1},
	{words: "strictly between", op: "between", val: "<", values: 2},
	{words: "between", op: "between", val: "<=", values: 2},
})

func splitWords(list []check) []check {
	for i := range list {
		list[i].each = strings.Fields(list[i].words)
	}
	return list
}

// Verbs that relate two values by themselves. They have one word, or two like
// "starts with".
var verbs = []struct {
	word, plain, op string
	formula         bool
}{
	{"contains", "contain", "contains", true},
	{"starts with", "start with", "startsWith", true},
	{"ends with", "end with", "endsWith", true},
	{"equals", "equal", "==", false},
	{"exceeds", "exceed", ">", false},
}
