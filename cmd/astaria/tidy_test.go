package main

import (
	"bufio"
	"bytes"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"astaria/internal/chat"
)

// What each untidy program may be asked, in order.
var untidy = map[string][]string{
	"01-compare": {"9.9", "9.11"},
	"11-blanks":  {"0", "3"},
}

// spelled ignores spacing, end marks and the capital that starts a sentence.
func spelled(s string) string {
	s = regexp.MustCompile(`(?m)^\s*([A-Za-z])`).ReplaceAllStringFunc(s, strings.ToLower)
	s = regexp.MustCompile(`(, )([a-z])`).ReplaceAllString(s, "$1$2")
	s = regexp.MustCompile(`(?m)\.\s*$`).ReplaceAllString(s, "")
	return strings.Join(strings.Fields(s), " ")
}

func TestUntidyPrograms(t *testing.T) {
	files, _ := filepath.Glob("testdata/messy/*.tidy.astr")
	if len(files) != 12 {
		t.Fatal("found", len(files))
	}
	for _, tidy := range files {
		name := strings.TrimSuffix(filepath.Base(tidy), ".tidy.astr")
		t.Run(name, func(t *testing.T) {
			path := source(t, readFile(t, "testdata/messy/"+name+".astr"))
			var out, talk bytes.Buffer
			answers := strings.Join(append(untidy[name], ""), "\n")
			c := cli{ask: &chat.Screen{In: bufio.NewReader(strings.NewReader(answers)), Out: &talk}, in: strings.NewReader(""), out: &out, err: &talk}
			code := c.execute([]string{"run", path})
			want := invoke("", "run", tidy)
			t.Logf("\n%s\n%s", talk.String(), out.String())
			if n := strings.Count(talk.String(), "You: "); n != len(untidy[name]) {
				t.Errorf("%d questions, want %d", n, len(untidy[name]))
			}
			if code != 0 || want.code != 0 || out.String() != want.out {
				t.Errorf("exit %d, got %q, want %q", code, out.String(), want.out)
			}
			if got, want := readFile(t, path), readFile(t, tidy); spelled(got) != spelled(want) {
				t.Errorf("got\n%s\nwant\n%s", got, want)
			}
		})
	}
}

// Each program was written the way other languages write it. Tidying asks
// nothing and the result is the one those languages give.
var borrowed = [][2]string{
	{"x = 5\nif x > 3 and x < 10:\n    print(\"mid\")\nelse:\n    print(\"out\")\n", "mid\n"},
	{"for i in range(5):\n    print(i)\n", "0\n1\n2\n3\n4\n"},
	{"n = 0\nfor i in range(n):\n    print(i)\nprint(\"end\")\n", "end\n"},
	{"for i in range(1, 16):\n    if i % 15 == 0:\n        print(\"FizzBuzz\")\n    elif i % 3 == 0:\n        print(\"Fizz\")\n    elif i % 5 == 0:\n        print(\"Buzz\")\n    else:\n        print(i)\n", "1\n2\nFizz\n4\nBuzz\nFizz\n7\n8\nFizz\nBuzz\n11\nFizz\n13\n14\nFizzBuzz\n"},
	{"def add(a, b):\n    return a + b\n\nprint(add(2, 3))\n", "5\n"},
	{"if 1 < 2:\n    found = \"yes\"\nprint(found)\n", "yes\n"},
	{"N = 5\nn = 3\nprint(N - n)\n", "2\n"},
	{"total = 0\nfor x in [1, 2, 3]:\n    total = total + x\nprint(total)\n", "6\n"},
	{"items = [\"b\", \"a\"]\nitems.append(\"c\")\nitems.sort()\nprint(len(items))\n", "3\n"},
	{"name = \"Mina\"\nprint(f\"Hi {name}!\")\nprint('single')\n", "Hi Mina!\nsingle\n"},
	{"x = 10  # start\n# lower it\nx -= 2 * 3\nprint(x)\n", "4\n"},
	{"x = 2\nx *= 3 + 1\nprint(x)\n", "8\n"},
	{"a = 7\nb = 2\nprint(a // b, a % b)\n", "3 1\n"},
	{"def fact(n):\n    if n <= 1:\n        return 1\n    return n * fact(n - 1)\nprint(fact(6))\n", "720\n"},
	{"while True:\n    break\nprint(\"ok\")\n", "ok\n"},
	{"stock = {\"a\": 1}\nstock[\"b\"] = 2\nprint(stock[\"b\"])\n", "2\n"},
	{"s = \"a\"\ns += \"b\"\nprint(s)\n", "ab\n"},
	{"x = 1\ndef f():\n    x = 2\n    return x\nprint(f(), x)\n", "2 1\n"},
	{"nums = [3, 1, 2]\nprint(max(nums), min(nums))\n", "3 1\n"},
	{"x = 5\nif not x > 9:\n    print(\"small\")\n", "small\n"},
	{"for i in range(3):\n    for j in range(2):\n        print(i * j)\n", "0\n0\n0\n1\n0\n2\n"},
	{"count = 0\nwhile count < 3:\n    count += 1\n    if count == 2:\n        continue\n    print(count)\n", "1\n3\n"},
	{"x = 0.1 + 0.2\nprint(round(x, 2))\n", "0.3\n"},
	{"x = -7\nprint(x // 2, x % 3)\n", "-4 2\n"},
	{"x = 5\nif x == 5: print(\"five\")\n", "five\n"},
	{"word = \"hello\"\nfor c in word:\n    print(c)\n", "h\ne\nl\nl\no\n"},
	{"print(2 ** 3)\n", "8\n"},
	{"x = 10\nx = x - 3 - 2\nprint(x)\n", "5\n"},
	{"x = \"5\"\nprint(int(x) + 1)\n", "6\n"},
	{"print(\"total: \" + str(3))\n", "total: 3\n"},
	{"if 5 in [1, 5]:\n    print(\"in\")\n", "in\n"},
	{"x = None\nif x is None:\n    print(\"none\")\n", "none\n"},
	{"x = 3\nif x == 1 or x == 3:\n    print(\"odd\")\n", "odd\n"},
	{"let total = 0;\nfor (let i = 1; i <= 4; i++) {\n  if (i % 2 === 0) {\n    total += i;\n  } else {\n    console.log(\"odd\", i);\n  }\n}\nconsole.log(total);\n", "odd 1\nodd 3\n6\n"},
	{"function square(n) {\n  return n * n;\n}\nconsole.log(square(7));\n", "49\n"},
	{"const names = [\"Kim\", \"Lee\"];\nfor (const n of names) {\n  console.log(\"Hi \" + n);\n}\n", "Hi Kim\nHi Lee\n"},
	{"let x be 10\nif x is bigger than 5 then print \"big\"\n", "big\n"},
	{"let price be 100.\nlet tax be 0.1\nprint \"Total: \", price + price * tax\n", "Total: 110\n"},
	{"repeat 3 times\n  print \"hey\"\n", "hey\nhey\nhey\n"},
	{"let n be 5\nrepeat until n is 3\n  subtract 1 from n\nprint n\n", "3\n"},
	{"Let `n` be 3\nIf n > 2 and n < 5:\n  Print \"ok\"\n", "ok\n"},
	{"let x = 5\nlet x = x + 1\nprint x\n", "6\n"},
	{"x = 1\nif x == 1 {\n  x = 2\n}\nprint x\n", "2\n"},
	{"Let `A` be 1.\nLet `a` be 2.\nprint A\n", "1\n"},
	{"print 9.9 > 9.11\n", "true\n"},
	{"let x be 9.11\nif x > 9.9: print \"no\"\nelse: print \"yes\"\n", "yes\n"},
	{"print \"x = 5\"\nprint \"a, b\"\nprint \"if x > 3:\"\n", "x = 5\na, b\nif x > 3:\n"},
	{"let s be \"1 + 1\"\nprint s\n", "1 + 1\n"},
	{"x = 10\nprint \"x is \" + x\n", "x is 10\n"},
	{"x = 2\ny = 3\nprint x - y * 2\n", "-4\n"},
	{"x = 10\nx /= 2 + 3\nprint x\n", "2\n"},
	{"print \"http://x.com\" // link\n", "http://x.com\n"},
	{"for i = 1 to 3\n  print i\n", "1\n2\n3\n"},
	{"for i from 3 down to 1:\n  print i\n", "3\n2\n1\n"},
	{"let i be 0\nwhile i < 3 {\n  i++\n  if (i == 2) { continue; }\n  print i\n}\n", "1\n3\n"},
	{"x = 5\nif x > 3 or x < 1 and x == 0:\n  print \"a\"\n", "a\n"},
	{"x = 5\nif (x > 3 or x < 1) and x == 0:\n  print \"a\"\nprint \"b\"\n", "b\n"},
	{"task Half(n)\n  return n / 2\nprint Half(3)\n", "1.5\n"},
	{"total = 0\nfor i in 1 to 3\n  total += i\nprint total\n", "6\n"},
	{"x = \"5\"\nif x == 5:\n  print \"same\"\nelse:\n  print \"different\"\n", "different\n"},
	{"print \"He said \\\"hi\\\"\"\n", "He said \"hi\"\n"},
	{"print(\"a\\nb\\t'c'\")\n", "a\nb\t'c'\n"},
	{"name = 'Kim'\nprint(f'Hi {name}\\n!')\n", "Hi Kim\n!\n"},
	{"Print \"a\\nb\".\nx = 1\nprint(x)\n", "a\\nb\n1\n"},
	{"print \"http://x.com\" // link\n", "http://x.com\n"},
	{"x = 7 // 2\nprint x\n", "3\n"},
	{"x = 3 # three\nprint x\n", "3\n"},
	{"let s be \"#1 fan\" # note\nprint s\n", "#1 fan\n"},
	{"x = 5\nif x>3:\n    y = 1\nelse:\n    y = 2\nprint(y)\n", "1\n"},
	{"for i in range(3): print(i)\n", "0\n1\n2\n"},
	{"x = 5\nprint(1 < x < 3)\n", "false\n"},
}

func TestTidyingKeepsMeaning(t *testing.T) {
	for _, c := range borrowed {
		path := source(t, c[0])
		var out, talk bytes.Buffer
		run := cli{ask: &chat.Screen{In: bufio.NewReader(strings.NewReader("")), Out: &talk}, in: strings.NewReader(""), out: &out, err: &talk}
		code := run.execute([]string{"run", path})
		if code != 0 || out.String() != c[1] || strings.Contains(talk.String(), "You: ") {
			t.Errorf("exit %d, got %q, want %q\n%s\n%s", code, out.String(), c[1], readFile(t, path), talk.String())
		}
		// Tidying what is already tidy changes nothing.
		once := readFile(t, path)
		run.execute([]string{"check", path})
		if again := readFile(t, path); again != once {
			t.Errorf("changed again:\n%s\n%s", once, again)
		}
	}
}

// Nobody to ask means nothing is touched.
func TestNobodyThereToTidy(t *testing.T) {
	path := source(t, borrowed[0][0])
	var out, talk bytes.Buffer
	run := cli{in: strings.NewReader(""), out: &out, err: &talk}
	if code := run.execute([]string{"run", path}); code != 2 || readFile(t, path) != borrowed[0][0] {
		t.Errorf("exit %d\n%s\n%s", code, talk.String(), readFile(t, path))
	}
}

// What a file says cannot do anything to the terminal it is shown on.
func TestQuestionsShowControlCharacters(t *testing.T) {
	var out bytes.Buffer
	a := &chat.Screen{In: bufio.NewReader(strings.NewReader("1\n")), Out: &out}
	a.Say("Line#1  print \x1b[2J")
	a.Ask("What?\a")
	if strings.ContainsAny(out.String(), "\x1b\a") {
		t.Errorf("%q", out.String())
	}
}
