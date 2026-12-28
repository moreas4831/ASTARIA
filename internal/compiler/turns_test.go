package compiler

import (
	"strings"
	"testing"
)

// Each of these talks once went wrong. What matters is the file at the end.
func TestTurns(t *testing.T) {
	const twoTasks = "Task: One\n    Inputs: `a`\n    Return 0.\n\nTak: Two\n    Inputs: `a`, `b`\n    Return 1.\n"
	const example = "Task: T\n    Return {}.\n    Examples:\n        - Input:\n          Output:\"a\": 2}\n"
	for _, c := range []struct {
		name, src, answers, want string
	}{
		{"the header of an open block is left out", "", "if 1 is positive;;print 1;;/change;;1;;skip;;print 2;;done", "Print 2.\n"},
		{"and that is taken back", "", "if 1 is positive;;print 1;;/change;;1;;skip;;/back;;done;;done", "If 1 is positive:\n    Print 1.\n"},
		{"back within the values of an example", "", "given a and b, return a * b;;examples;;3;;4;;/back;;5;;15;;done;;done",
			"Given `a` and `b`, return $a * b$.\n\n## Examples\n\n| `a` | `b` | Output |\n|---|---|---|\n| 3 | 5 | 15 |\n"},
		{"back from what an answer means", "", "print x;;2;;zz qq;;/back;;3;;done", "Let `x` be 3.\nPrint `x`.\n"},
		{"back from a second text", "", "## note;;hello;;## other;;/back;;more;;done;;done;;done", "# Context\n\n## `note`\n> hello\n> more\n"},
		{"done once is enough", "", "given a, return a * 2;;# References;;Before you start:;;text;;done;;done;;done",
			"# References\n- text\n\n# Instructions\nGiven `a`, return $a * 2$.\n"},
		{"a dot of its own", "", "given a, return a * 2.;;done", "Given `a`, return $a * 2$.\n"},
		{"a value has no place above Given", "Given `a`, please return $a * b$.\n", "1", "Given `a` and `b`, please return $a * b$.\n"},
		{"a wrong bracket goes with the value", "Let `x` be].\nPrint `x`.\n", "3", "Let `x` be 3.\nPrint `x`.\n"},
		{"a cell of a table", "Given `n`, return $n * 2$.\n\n## Examples\n\n| `n` | Output |\n|---|---|\n| `x` | 6 |\n", "3",
			"Given `n`, return $n * 2$.\n\n## Examples\n\n| `n` | Output |\n|---|---|\n| 3 | 6 |\n"},
		{"the only example is taken out", "Given `n`, return $n * 2$.\n\n## Examples\n\n| `n` | Output |\n|---|---|\n| 3 |6\"} |\n", "| 4 | 8 |",
			"Given `n`, return $n * 2$.\n\n## Examples\n\n| `n` | Output |\n|---|---|\n| 4 | 8 |\n"},
		{"a table with only its head", "Given `n`, return $n * 2$.\n\n## Examples\n\n| `n` | Output |\n", "4;;8",
			"Given `n`, return $n * 2$.\n\n## Examples\n\n| `n` | Output |\n|---|---|\n| 4 | 8 |\n"},
		{"Otherwise tells an If from a While", "Let `n` be 1.\n`n` is less than 3:\n    Print 1.\nOtherwise:\n    Print 2.\n", "if n is less than 3:",
			"Let `n` be 1.\nIf `n` is less than 3:\n    Print 1.\nOtherwise:\n    Print 2.\n"},
		{"a second task with a misspelled word", twoTasks, "1", strings.Replace(twoTasks, "Tak", "Task", 1)},
		{"a task without its word", ": Two\n    Inputs: `a`\n    Return 1.\n", "Task: Two", "Task: Two\n    Inputs: `a`\n    Return 1.\n"},
		{"a section without its name", "#\n- Do not read files.\n\n# Instructions\n\nPrint 1.\n", "# Guardrails", "# Guardrails\n- Do not read files.\n\n# Instructions\n\nPrint 1.\n"},
		{"a name for a heading", "# Context\n\n##\n> hello\n\n# Instructions\n\nPrint 1.\n", "2;;Stop loop.", "# Context\n\n## `Stop_loop`\n> hello\n\n# Instructions\n\nPrint 1.\n"},
		{"a type whose name is also a word", "Stuct: Order\n    - `n`: Integer\nLet `a` be $Order(n=3)$.\nPrint $a.n$.\n", "1", "Struct: Order\n    - `n`: Integer\nLet `a` be $Order(n=3)$.\nPrint $a.n$.\n"},
		{"a type used like a value", "Struct: Status\n    - `n`: Integer\nLet `a` be 1.\nPrint `Status`.\n", "1", "Struct: Status\n    - `n`: Integer\nLet `a` be 1.\nPrint `a`.\n"},
		{"a sentence is not a file", "# References\n- text\n- Do not read files.\n\n# Instructions\n\nPrint 1.\n", "skip", "# References\n- text\n\n# Instructions\n\nPrint 1.\n"},
		{"a link to a file that is not there", "", "# References;;[board](Fetch.astr);;done;;print 1;;done", "Print 1.\n"},
		{"a name without a text", "# Context\n\n## `a`\n\n## `b`\n```\n1. Hi\n```\n\n# Instructions\n\nPrint `b`.\n", "Yes", "# Context\n\n## `a`\n> Yes\n\n## `b`\n```\n1. Hi\n```\n\n# Instructions\n\nPrint `b`.\n"},
		{"an output with a dash", example, "- Output: {\"a\": 2}", strings.Replace(example, "Output:\"a\": 2}", "Output: {\"a\": 2}", 1)},
		{"the default of a type with items", "Enum: Color\n    - Blue\n    - Red\nStruct: Pen\n    - `color`: Color, defaulting to\nPrint 1.\n", "2",
			"Enum: Color\n    - Blue\n    - Red\nStruct: Pen\n    - `color`: Color, defaulting to $Color.Red$\nPrint 1.\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			after, s, err := talk(t, c.src, strings.Split(c.answers, ";;")...)
			if err != nil || strings.TrimRight(after, "\n") != strings.TrimRight(c.want, "\n") {
				t.Errorf("%s\n%v\n%s", s.log.String(), err, after)
			}
		})
	}
	// Several mistakes at once. Every one is settled by itself, so what is wrong
	// around a row has no say in what the row is.
	for _, c := range []struct {
		name, src, answers, want string
	}{
		{"a text that begins on the row of its name", "# Context\n\n## `a` ```\n1. Hi\n\n# No heading\n```\n\nInstructions\n\nPrint `a`.\n", "",
			"# Context\n\n## `a`\n```\n1. Hi\n\n# No heading\n```\n\n# Instructions\n\nPrint `a`.\n"},
		{"no step becomes a text under a heading that is a guess", "# References\n- text\n\n#\n\nTry:\n    Print 1.\nFinally:\n    Prnt 2.\n", "# Instructions;;1",
			"# References\n- text\n\n# Instructions\n\nTry:\n    Print 1.\nFinally:\n    Print 2.\n"},
		{"a section is no comment", "# Guardrails - Do not read files.\n\n# Context\n# `a`\n> Hi\n\n# Instructions Let `b` be 1.\n\nPrint `b`.\n", "",
			"# Guardrails\n- Do not read files.\n\n# Context\n## `a`\n> Hi\n\n# Instructions\nLet `b` be 1.\n\nPrint `b`.\n"},
		{"a step is no title", "`a` be \"Mina\".\nLet be 3.\n\nPrint `a`.\n", "let a be \"Mina\";;b", "Let `a` be \"Mina\".\nLet `b` be 3.\n\nPrint `a`.\n"},
		{"what follows a header stands under it", "For each `a` in [1, 2]: Try:\n        - Print `a`.\nCatch ValueError:\n        - Print 0.\n", "For each a in [1, 2]:;;skip",
			"For each `a` in [1, 2]:\n        - Print `a`.\n"},
		{"a field above a broken one", "Struct: S\n    -: Integer\n    -: String\nPrint 1.\n", "1;;- `a`: Integer;;1;;- `b`: String", "Struct: S\n    - `a`: Integer\n    - `b`: String\nPrint 1.\n"},
		{"the whole header instead of its name", "Task:\n    Inputs: `a`\n  Guardrails:\n        - Do not read files.\n    Print `a`.\n\nPrint 1.\n", "Task: T;;1;;1",
			"Task: T\n    Inputs: `a`\n    Guardrails:\n          - Do not read files.\n    Print `a`.\n\nPrint 1.\n"},
		{"the colon that is there already", "Let `a` be 4.\nDepending on `a`:\n    :\n        Print 1.\n    Otherwise:\n        Print 2.\n", "4:",
			"Let `a` be 4.\nDepending on `a`:\n    4:\n        Print 1.\n    Otherwise:\n        Print 2.\n"},
		{"an output below a broken input", "Task: T\n    Inputs: `a`\n    Return [\"b\", \"c\"].\n    Examples:\n        - Ipnut: 3\n          Output: [\"b, \"c\"]\n\nPrint $T(1)$.\n", "Output: [\"b\", \"c\"]",
			"Task: T\n    Inputs: `a`\n    Return [\"b\", \"c\"].\n    Examples:\n        - Input: 3\n          Output: [\"b\", \"c\"]\n\nPrint $T(1)$.\n"},
		{"an Otherwise that has moved", "Let `a` be 1.\nIf `a` is at least 2: Print 1.\n  Otherwise, if `a` equals 1:\n    Print 2.\n", "1",
			"Let `a` be 1.\nIf `a` is at least 2:\n  Print 1.\nOtherwise, if `a` equals 1:\n  Print 2.\n"},
		{"a broken Catch is asked about before its Try", "For each `a` in [1, 2]:\n  Try:\n        - Print `a`.\n    ValueError:\n        - Prnt 0.\n", "2;;Catch ValueError:;;1",
			"For each `a` in [1, 2]:\n  Try:\n        - Print `a`.\n  Catch ValueError:\n      - Print 0.\n"},
		{"a row that was in two parts is typed as one", "Let `a` be [1].\nDepending on $length(a)$:\n    1: Set $a[0]$ to.\n    Otherwise:\n        Print 2.\n", "1: Set $a[0]$ to 3.",
			"Let `a` be [1].\nDepending on $length(a)$:\n    1:\n        Set $a[0]$ to 3.\n    Otherwise:\n        Print 2.\n"},
		{"the whole row instead of the name in it", "Define as a type of ValueError.\nPrint 1.\n", "Define LimitError as a type of ValueError.",
			"Define LimitError as a type of ValueError.\nPrint 1.\n"},
		{"a field that is one of a list", "Enum: Status\n    - Done\n    - Pending\n\nStruct: Order\n    - `id`: Integer\n    - `status`: Status, defaulting to $Status.Pending$\n\nLet `a` be $Order(id=1)$.\nSet $a.status$ to.\nPrint $a.status.value$.\n", "1",
			"Enum: Status\n    - Done\n    - Pending\n\nStruct: Order\n    - `id`: Integer\n    - `status`: Status, defaulting to $Status.Pending$\n\nLet `a` be $Order(id=1)$.\nSet $a.status$ to $Status.Done$.\nPrint $a.status.value$.\n"},
		{"an answer goes to the row of the question", "Print 1, \" , 2.\n\nTask: T\n    Let `a` be \"\nDear you,\n\".\n    Return `a`.\n\nPrint $T()$.\n", "Print 5.",
			"Print 5.\n\nTask: T\n    Let `a` be \"\nDear you,\n\".\n    Return `a`.\n\nPrint $T()$.\n"},
		{"a row that was typed again does not slip into a loop", "Task: T\n  Inputs: `a`\n  1. Let `b` be 0.\n  2. For each `n` in `a`:\n        - If `n` equals 7, return `n`.\n    3. 0.\n\nPrint $T([1, 7])$.\n", "2;;3. Return 0.",
			"Task: T\n  Inputs: `a`\n  1. Let `b` be 0.\n  2. For each `n` in `a`:\n        - If `n` equals 7, return `n`.\n  3. Return 0.\n\nPrint $T([1, 7])$.\n"},
		{"a task that can still give something back is not just run", "Task: One\n    Return 1.\n\nTask: T\n    1. Let `a` be 2.\n    2. $One()$.\n\n$T()$.\n", "2. Return $One()$.;;1",
			"Task: One\n    Return 1.\n\nTask: T\n    1. Let `a` be 2.\n    2. Return $One()$.\n\nPrint $T()$.\n"},
		{"a row out of line that is no row", "Task: T\n    Inputs: `a`\n  Instructions:\n        1. Print `a`.\n\nPerform $T(1)$.\n", "if x is;;1",
			"Task: T\n    Inputs: `a`\n    Instructions:\n          1. Print `a`.\n\nPerform $T(1)$.\n"},
		{"a Try and its Catch move together", "For eah `a` in [1, 2]:\nTry:\n        - Prnt `a`.\nCatch ValueError:\n        - Prnt 0.\n", "For each a in [1, 2]:;;5;;1;;1",
			"For each `a` in [1, 2]:\n        Try:\n                - Print `a`.\n        Catch ValueError:\n                - Print 0.\n"},
		{"two rows that moved together", "Task: T\n  Inputs: `a`\n  Guardrails:\n        - Do not read files.\n    Print \"A: \", `a`.\n    Return `a`.\n\nIf $T(1)$ equals 1:\n    Print 2.\n", "1",
			"Task: T\n  Inputs: `a`\n  Guardrails:\n        - Do not read files.\n  Print \"A: \", `a`.\n  Return `a`.\n\nIf $T(1)$ equals 1:\n    Print 2.\n"},
		{"only the colon is left of a heading", "Task: T\n    Inputs: `a`\n    Return `a`.\n    Output Format:\n        Return an Integer.\n    :\n        - Input: 3\n          Output: 3\n\nPrint $T(1)$.\n", "Examples:",
			"Task: T\n    Inputs: `a`\n    Return `a`.\n    Output Format:\n        Return an Integer.\n    Examples:\n        - Input: 3\n          Output: 3\n\nPrint $T(1)$.\n"},
		{"two strings that were not closed", "Given `a`:\n1. If `a` equals \"b., return 1.\n2. Return 2.\n\n## Examples\n| `a` | Output |\n|---|---|\n| \"b.\" | 1 |\n| \"c | 2 |\n", "1;;1. If `a` equals \"b.\", return 1.",
			"Given `a`:\n1. If `a` equals \"b.\":\n    Return 1.\n2. Return 2.\n\n## Examples\n| `a` | Output |\n|---|---|\n| \"b.\" | 1 |\n| \"c\" | 2 |\n"},
		{"a step on the row of a field", "Struct: Order\n    - `id`: Integer\n    - `n`: Integer\n\nLet `second` be an Order:\n    - `id`: 2\n    - `n`: 500 Set $second.id$ to 7.\nPrint $second.id$.\n", "- `n`: 500",
			"Struct: Order\n    - `id`: Integer\n    - `n`: Integer\n\nLet `second` be an Order:\n    - `id`: 2\n    - `n`: 500\nPrint $second.id$.\n"},
		{"a text without its first quote", "Let `name` be \"Mina\".\nLet `poem` be\n    Dear ${name},\n\n    if a > b:\n    1. it's fine\n\".\nPrint `poem`.\n", "",
			"Let `name` be \"Mina\".\nLet `poem` be \"\n    Dear ${name},\n\n    if a > b:\n    1. it's fine\n\".\nPrint `poem`.\n"},
		{"and one in a task", "Task: Letter\n    Inputs: `who`\n    Let `body` be\nDear ${who},\n\n- See you soon.\n  Bye\n\".\n    If `who` equals \"Mina\":\n        Print `body`.\n    Return `body`.\n\nPrint $Letter(\"a\")$.\n", "",
			"Task: Letter\n    Inputs: `who`\n    Let `body` be \"\nDear ${who},\n\n- See you soon.\n  Bye\n\".\n    If `who` equals \"Mina\":\n        Print `body`.\n    Return `body`.\n\nPrint $Letter(\"a\")$.\n"},
		{"the enum that has the value", "Enum: Coor\n    - Red\n    - Green\n\nPrint $Color.Red$.\n", "1",
			"Enum: Coor\n    - Red\n    - Green\n\nPrint $Coor.Red$.\n"},
		{"or its name is wrong", "Enum: Coor\n    - Red\n    - Green\n\nPrint $Color.Red$.\n", "2",
			"Enum: Color\n    - Red\n    - Green\n\nPrint $Color.Red$.\n"},
		{"a value that the enum lost", "Enum: Color\n    - Green\n    -\n\nPrint $Color.Red$.\n", "2;;2",
			"Enum: Color\n    - Green\n    - Red\n\nPrint $Color.Red$.\n"},
		{"two loops on one row", "# Context\n\n## `redis`\n> a\n\n# Instructions\n1. Let `emojis` be [\"a\", \"b\"].\n2. Let `lines` be [\"a\"].\n3. For each `line` in `lines`: - For each `emoji` in `emojis`:\n- If `line` contains `emoji`, please print `line`.\n", "3. For each `line` in `lines`:;;10;;- If `line` contains \"a\", please print `line`.",
			"# Context\n\n## `redis`\n> a\n\n# Instructions\n1. Let `emojis` be [\"a\", \"b\"].\n2. Let `lines` be [\"a\"].\n3. For each `line` in `lines`:\n    - If `line` contains \"a\", please print `line`.\n"},
		{"a header that is typed with its step", "Let `line` be \"a\".\nIf `line` contains `emoji`:\n    Please print `line`.\n", "3;;3;;If `line` contains \"a\", please print `line`.",
			"Let `line` be \"a\".\nLet `emoji` be 3.\nIf `line` contains \"a\":\n    Please print `line`.\n"},
		{"an enum that lost its name and the value", "Enum: Cloor\n    - Green\n\nPrint $Color.Red$.\n", "2;;2",
			"Enum: Color\n    - Green\n    - Red\n\nPrint $Color.Red$.\n"},
		{"only the chosen row moves", "Task: T\n    Inputs: `a`\n    Constraints:\n        Before you start:\n- `a` is positive.\n    Instructions:\n        1. Return `a`.\n", "5",
			"Task: T\n    Inputs: `a`\n    Constraints:\n        Before you start:\n            - `a` is positive.\n    Instructions:\n        1. Return `a`.\n"},
		{"a name of another branch is not here yet", "", "if 1 == 1;;depth = 1;;done;;if 2 == 2;;depth = 2;;done;;done",
			"If 1 is equal to 1:\n    Let `depth` be 1.\nIf 2 is equal to 2:\n    Let `depth` be 2.\n"},
		{"a variable called output", "output = \"a\"\noutput = output + \"b\"\noutput output\n", "",
			"Let `output` be \"a\".\nSet `output` to $output + \"b\"$.\nPrint `output`.\n"},
		{"a good row outside its block", "Enum: Status\n    - Pending: \"p\"\n- Completed: \"c\"\nPrint \"x\".\n", "1",
			"Enum: Status\n    - Pending: \"p\"\n    - Completed: \"c\"\nPrint \"x\".\n"},
		{"a good row that cuts a Try", "Task: R\n    Try:\n        - Let `a` be 1.\n    - Return `a`.\n    Catch ValueError:\n        - Return 2.\n", "1",
			"Task: R\n    Try:\n        - Let `a` be 1.\n        - Return `a`.\n    Catch ValueError:\n        - Return 2.\n"},
		{"text is joined and numbers are added", "out = \"\"\nn = 0\nfor c in [\"a\"]:\n    out += c\n    n += 1\n", "",
			"Let `out` be \"\".\nLet `n` be 0.\nFor each `c` in [\"a\"]:\n    Set `out` to $out + c$.\n    Add 1 to `n`.\n"},
		{"a text keeps its numbers", "# Context\n## notes\n1. Bring water.\n\n# Instructions\nPrint `notes`.\n", "",
			"# Context\n## `notes`\n> 1. Bring water.\n\n# Instructions\nPrint `notes`.\n"},
		{"a task with a mistake in each part", "# Guardrails\n- Do not write to files.\n\n# Context\n## `comment`\n> Nice shop!\n\n# Instructions\nLet be 1200.\n\nTask: Review\n    Inuts: `text`\n    Guardrails:\n        - Do not change `price`.\n        - Do not read files.\nPrint \"Comment: \", `text`.\n    Return the length of `text.\n\nLet `size` be $Review(comment)$.\nIf `size` is greater than 5, print \"The price is \", `price`, \".\".\n", "1;;price",
			"# Guardrails\n- Do not write to files.\n\n# Context\n## `comment`\n> Nice shop!\n\n# Instructions\nLet `price` be 1200.\n\nTask: Review\n    Inputs: `text`\n    Guardrails:\n        - Do not change `price`.\n        - Do not read files.\n    Print \"Comment: \", `text`.\n    Return the length of `text`.\n\nLet `size` be $Review(comment)$.\nIf `size` is greater than 5, print \"The price is \", `price`, \".\".\n"},
		{"most steps are two spaces wide", "Task: Letter\n  Inputs: `who`\n    Let `body` be \"\nDear ${who},\n\n  Bye\n\".\n  If `who` equals \"Mina\":\nPrint `body`.\n  Return `body`.\n\nPerform $Letter(\"a\")$.\n", "1;;9;;2",
			"Task: Letter\n  Inputs: `who`\n  Let `body` be \"\nDear ${who},\n\n  Bye\n\".\n  If `who` equals \"Mina\":\n    Print `body`.\n  Return `body`.\n\nPerform $Letter(\"a\")$.\n"},
		{"a row under one that is out of line", "Task: Find\n  Inputs: `post`\n    1. Let `all` be [\"a\", \"b].\n    2. Let `found` be [].\n    3. Return `found`.\n\nPrint $Find(\"a\")$.\n", "1. Let `all` be [\"a\", \"b\"].;;1",
			"Task: Find\n  Inputs: `post`\n  1. Let `all` be [\"a\", \"b\"].\n  2. Let `found` be [].\n  3. Return `found`.\n\nPrint $Find(\"a\")$.\n"},
		{"numbers that got lost", ". Let `a` be 1.\n2. Let `b` be 2.\n. Let `c` be 3.\n. If `c` equals 3:\n    - Print `c`.\n. Print `b`.\n", "1. Let a be 1.;;3. Let c be 3.;;4. If c equals 3:;;5. Print b",
			"1. Let `a` be 1.\n2. Let `b` be 2.\n3. Let `c` be 3.\n4. If `c` equals 3:\n    - Print `c`.\n5. Print `b`.\n"},
		{"an input without its name", "Task: Count\n    Inputs: `n`\n    Return $n + 1$.\n    Examples:\n        -: 3\n          Output: 4\n        - Input: 5\n          Output: 6\n\nPrint $Count(1)$.\n", "- Input: 3",
			"Task: Count\n    Inputs: `n`\n    Return $n + 1$.\n    Examples:\n        - Input: 3\n          Output: 4\n        - Input: 5\n          Output: 6\n\nPrint $Count(1)$.\n"},
		{"a Try that only its Catch tells", "Task: Label\n    Inputs: `n`\n    :\n        - Return $1 / n$.\n    Catch DivisionByZeroError:\n        - Return 0.\n\nPrint $Label(1)$.\n", "Try:",
			"Task: Label\n    Inputs: `n`\n    Try:\n        - Return $1 / n$.\n    Catch DivisionByZeroError:\n        - Return 0.\n\nPrint $Label(1)$.\n"},
		{"a right task that is typed again", "Task: Double\n    Inputs: `n`\n    Return $n * 2$.\n\nLet `results` be the results of the following concurrent tasks:\n    - Run $Double(1)$.\n  - Run $Double(2)$.\nPrint $results[0].value$.\n", "1",
			"Task: Double\n    Inputs: `n`\n    Return $n * 2$.\n\nLet `results` be the results of the following concurrent tasks:\n    - Run $Double(1)$.\n    - Run $Double(2)$.\nPrint $results[0].value$.\n"},
		{"a joined row with a number of the list outside", "# Title\n# References\n- http\n- json\n\n# Instructions\nGiven:\n\n1. Let `url` be \"https://m.io/${id}.json\".\n2. Let `response` be $http.get(url)$.\n3. Let `status` be $response[\"status\"]$.\n4 If `status` does not equal 200:\n    - Raise IOError with \"Could not get post\". 5. Return $json.parse(response[\"body\"])$.\n", "Given `id`:;;- Raise IOError with \"Could not get post\".",
			"# Title\n# References\n- http\n- json\n\n# Instructions\nGiven `id`:\n\n1. Let `url` be \"https://m.io/${id}.json\".\n2. Let `response` be $http.get(url)$.\n3. Let `status` be $response[\"status\"]$.\n4. If `status` does not equal 200:\n    - Raise IOError with \"Could not get post\".\n"},
		{"the two rows that are off", "Task: Post\n    Inputs: `id`\n    Instructions:\n      1. Let `post` be `id`.\n        2. Let `path` be \"post-${id}.txt\".\n        3. Print `path`.\n      4. Return `post`.\n\nPrint $Post(1)$.\n", "1;;1",
			"Task: Post\n    Inputs: `id`\n    Instructions:\n      1. Let `post` be `id`.\n      2. Let `path` be \"post-${id}.txt\".\n      3. Print `path`.\n      4. Return `post`.\n\nPrint $Post(1)$.\n"},
		{"and the other two", "Task: Post\n    Inputs: `id`\n    Instructions:\n      1. Let `post` be `id`.\n        2. Let `path` be \"post-${id}.txt\".\n        3. Print `path`.\n      4. Return `post`.\n\nPrint $Post(1)$.\n", "2;;1;;1",
			"Task: Post\n    Inputs: `id`\n    Instructions:\n      1. Let `post` be `id`.\n      2. Let `path` be \"post-${id}.txt\".\n      3. Print `path`.\n      4. Return `post`.\n\nPrint $Post(1)$.\n"},
		{"a task whose Return fell out", "# Instructions\nTask: Post\n    Inputs: `id`\n    Instructions:\n        1. Let `path` be \"post-${id}.txt\".\n2. Return `path`.\n\n$Post(1)$.\n", "1;;1",
			"# Instructions\nTask: Post\n    Inputs: `id`\n    Instructions:\n        1. Let `path` be \"post-${id}.txt\".\n        2. Return `path`.\n\nPrint $Post(1)$.\n"},
		{"fields without a colon or a dash", "Task: Summary\n    Inputs: `scores`\n    Return {\"count\": 1, \"first\": 2}.\n    Output Format:\nReturn a Dictionary with the following fields:\n            - `count` Integer\n            `first`: Integer\n\nPrint $Summary([5, 6])$.\n", "7",
			"Task: Summary\n    Inputs: `scores`\n    Return {\"count\": 1, \"first\": 2}.\n    Output Format:\n        Return a Dictionary with the following fields:\n                    - `count`: Integer\n                    - `first`: Integer\n\nPrint $Summary([5, 6])$.\n"},
		{"headers that only have a colon", "Let `a` be 1.\nIf `a` equals 2:\n    Print 1.\n:\n    Print 2.\nTry:\n    Print 3.\nCatch ValueError:\n    Print 4.\n:\n    Print 5.\n", "Otherwise:;;Finally:",
			"Let `a` be 1.\nIf `a` equals 2:\n    Print 1.\nOtherwise:\n    Print 2.\nTry:\n    Print 3.\nCatch ValueError:\n    Print 4.\nFinally:\n    Print 5.\n"},
		{"an enum after another one", "Enum: Size\n    - Big\n\nEnum: Color - Red\n    - Green\n\nPrint $Color.Red$.\n", "Enum: Color;;2",
			"Enum: Size\n    - Big\n\nEnum: Color\n    - Green\n    - Red\n\nPrint $Color.Red$.\n"},
		{"inputs without a colon", "Task: Match\n    Inputs `code`\n    Return {}.\n    Examples:\n        - Input: \"+-\"\n          Output: {}\n        - Input: \"[[]]\n          Output: {}\n\nPrint $Match(\"a\")$.\n", "",
			"Task: Match\n    Inputs: `code`\n    Return {}.\n    Examples:\n        - Input: \"+-\"\n          Output: {}\n        - Input: \"[[]]\"\n          Output: {}\n\nPrint $Match(\"a\")$.\n"},
		{"an example of a task with unknown inputs", "Task: Match\n    Inuts: `code`\n    Return {}.\n    Examples:\n        - Input: \"+-\"\n          Output: {}\n        - Input: \"[[]]\n          Output: {}\n\nPrint $Match(\"a\")$.\n", "- Input: \"[[]]\";;Inputs: code",
			"Task: Match\n    Inputs: `code`\n    Return {}.\n    Examples:\n        - Input: \"+-\"\n          Output: {}\n        - Input: \"[[]]\"\n          Output: {}\n\nPrint $Match(\"a\")$.\n"},
		{"a step that fell out, and one that is broken", "Task: Detect\n    Inputs: `n`\n    Instructions:\n        1. Let `label` be \"a\".\n        2. If `n` equals 1, set `label` to \"b\".\n3. Print `n`.\n        4. If `n` equals 3, set `label` to \"c.\n        5. Return `label`.\n\nPrint $Detect(1)$.\n", "1;;4. If `n` equals 3, set `label` to \"c\".",
			"Task: Detect\n    Inputs: `n`\n    Instructions:\n        1. Let `label` be \"a\".\n        2. If `n` equals 1, set `label` to \"b\".\n        3. Print `n`.\n        4. If `n` equals 3:\n            Set `label` to \"c\".\n        5. Return `label`.\n\nPrint $Detect(1)$.\n"},
		{"a field that does not line up", "Task: Summary\n    Inputs: `scores`\n    Return {\"count\": 1, \"first\": 2}.\n    Output Format:\nReturn a Dictionary with the following fields:\n            - `count`: Integer\n          - `first`: Integer\n\nPrint $Summary([5, 6])$.\n", "7;;1",
			"Task: Summary\n    Inputs: `scores`\n    Return {\"count\": 1, \"first\": 2}.\n    Output Format:\n        Return a Dictionary with the following fields:\n                    - `count`: Integer\n                    - `first`: Integer\n\nPrint $Summary([5, 6])$.\n"},
		{"a case on the row of its header", "Let `code` be 404.\nDepending on `code`: 200:\nPrint \"Fine.\".\n    404:\n        Print \"Not found.\".\n    Otherwise:\n        Print \"x\".\n", "Depending on `code`:;;200;;4;;1",
			"Let `code` be 404.\nDepending on `code`:\n    200:\n        Print \"Fine.\".\n    404:\n        Print \"Not found.\".\n    Otherwise:\n        Print \"x\".\n"},
		{"a header instead of a row", "# How much?\n\nGiven `balance` and `amount`, please return $balance - amount$.\n\n## Constraints\n\n- `balance` must be at least `amount`.\n\nBefore returning the result:\n- $result$ must not be negative.\n", "1;;Before you start:;;balance is greater than 1",
			"# How much?\n\nGiven `balance` and `amount`, please return $balance - amount$.\n\n## Constraints\n\nBefore you start:\n- `balance` is greater than 1.\n\nBefore returning the result:\n- $result$ must not be negative.\n"},
		{"a field after the constraints", "", "Struct: Order;;Constraints:;;x is 1;;done;;x;;done;;done",
			"Struct: Order\n    - `x`\n    Constraints:\n        At all times:\n            - `x` is equal to 1.\n"},
		{"the same row again means that its place is wrong", "Task: T\n    Instructions:\n        1. Return {\"b\": \"a\"}.\nOutput Format:\n- `b`: String\n", "1;;5",
			"Task: T\n    Instructions:\n        1. Return {\"b\": \"a\"}.\n    Output Format:\n        - `b`: String\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var answers []string
			if c.answers != "" {
				answers = strings.Split(c.answers, ";;")
			}
			after, s, err := talk(t, c.src, answers...)
			if err != nil || strings.TrimRight(after, "\n") != strings.TrimRight(c.want, "\n") {
				t.Errorf("%s\n%v\n%s", s.log.String(), err, after)
			}
		})
	}
	// What cannot be right there is not written.
	for _, c := range [][3]string{
		{"Task: T\n    Return 1.\n    Examples:\n        - Input: 10, 2\n          Output: 1\n", "zz qq ~~", "can't make"},
		{"Task: T\n    Return 1.\n    Examples:\n        - Input:\n          Output:\n", "skip", "can't be skipped"},
	} {
		if after, s, _ := talk(t, c[0], c[1]); after != c[0] || !strings.Contains(s.log.String(), c[2]) {
			t.Errorf("%s\n%s", s.log.String(), after)
		}
	}
	if _, s, _ := talk(t, "<!-- done --> Print.\n", "x and y and"); !strings.Contains(s.log.String(), "now says:\n    <!-- done --> Print \"x and y\".") {
		t.Error(s.log.String()) // It shows what it made of the answer.
	}
	// What would not work there is not offered, nor shown as an example.
	for _, c := range [][3]string{
		{"Let `a` be an Order:\nPrint 1.\n", "id: 3", "a number like 3, or text"},
		{"# Context\n\n## `a`\n```\nHi\n```\n\n# Instructions\nAdd 1 to $a[\"b\"]$.\n", "9", "again\n  2"},
		{"Let `a` be [1].\n$length(a)$, \" \", $length(a)$.\n", "/back", "Run $"},
		{"Let `a` be [1].\n$length(a)$, \" \", $length(a)$.\n", "/back", "Return $"},
		{"Task: T\n    Inputs: `a`, number of `b`\n    Constraints:\n        Before you start:\n            - `a` must be positive.\n    Return `a`.\n", "1", "print \"Hello\""},
		{"Let `a` be 1.\nIf `a` equals 2:\n    Print 1.\nOtherwise, `a` equals 3:\n    Print 2.\nOtherwise:\n    Print 3.\n", "2", "like: Otherwise:"},
		{"Let `a` be [1].\nTask: T\n    Constraints:\n        Before you start:\n            - `a` is greater than 5.\n    Return 1.\n", "3", "like: a is greater than 5"},
	} {
		if _, s, _ := talk(t, c[0], c[1]); strings.Contains(s.log.String(), c[2]) || !strings.Contains(s.log.String(), "Line#") {
			t.Errorf("%q\n%s", c[2], s.log.String())
		}
	}
}
