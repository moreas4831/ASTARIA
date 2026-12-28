package compiler

import (
	"strings"
	"testing"
)

// Blocks of other languages, and what they become.
func TestBlocks(t *testing.T) {
	for name, c := range map[string]struct{ src, want string }{
		"switch": {"let x = 2;\nswitch (x) {\n    case 1:\n        print(\"a\");\n        break;\n    default:\n        print(\"b\");\n}\n",
			"Let `x` be 2.\nDepending on `x`:\n    1:\n        Print \"a\".\n    Otherwise:\n        Print \"b\".\n"},
		"labels together, the rest first": {"let x = 2;\nswitch (x)\n{\n    default: print(\"b\"); break;\n    case 1:\n    case 2: print(\"a\"); break;\n}\n",
			"Let `x` be 2.\nIf `x` is one of [1, 2]:\n    Print \"a\".\nOtherwise:\n    Print \"b\".\n"},
		"a case that does nothing": {"let x = 2;\nswitch (x) {\n    case 1:\n        break;\n    default:\n        print(\"b\");\n}\n",
			"Let `x` be 2.\nIf `x` is not equal to 1:\n    Print \"b\".\n"},
		"a loop in a case": {"let x = 1;\nswitch (x) {\n    case 1: {\n        while (true) {\n            break;\n        }\n        break;\n    }\n}\n",
			"Let `x` be 1.\nDepending on `x`:\n    1:\n        while (true):\n            Stop the loop.\n"},
		"match": {"x = 2\nmatch x:\n    case 1 | 2:\n        print(\"a\")\n    case _:\n        print(\"b\")\n",
			"Let `x` be 2.\nIf `x` is one of [1, 2]:\n    Print \"a\".\nOtherwise:\n    Print \"b\".\n"},
		"try": {"try:\n    print(1)\nexcept (KeyError, IndexError) as e:\n    print(e)\nexcept Exception:\n    raise\n",
			"try:\n    Print 1.\nCatch KeyError or IndexError as `e`:\n    Print $e.message$.\nCatch Error:\n    Raise the error again.\n"},
		"catch": {"try {\n    throw new Error(\"bad\");\n} catch (e) {\n    print(\"no: \" + e.message);\n}\n",
			"try:\n    Raise Error with \"bad\".\nCatch `e`:\n    Print \"no: \", $e.message$.\n"},
		"a name made in a handler": {"try:\n    print(1)\nexcept:\n    y = 2\nprint(y)\n",
			"Let `y` be null.\ntry:\n    Print 1.\nCatch:\n    Set `y` to 2.\nPrint `y`.\n"},
	} {
		if after, s, err := talk(t, c.src); err != nil || after != c.want {
			t.Errorf("%s: %v\n%s\n%s", name, err, s.log.String(), after)
		}
	}
}

// Languages do not agree on a case without a break, so it is asked about once.
func TestCaseWithoutBreak(t *testing.T) {
	src := "let x = 1;\nswitch (x) {\n    case 1:\n        print(1);\n    case 2:\n        print(2);\n    case 3:\n        print(3);\n}\n"
	for answer, want := range map[string]string{
		"1": "    1:\n        Print 1.\n        Print 2.\n        Print 3.\n    2:\n        Print 2.\n        Print 3.\n    3:\n        Print 3.\n",
		"2": "    1:\n        Print 1.\n    2:\n        Print 2.\n    3:\n        Print 3.\n",
	} {
		if after, s, err := talk(t, src, answer); err != nil || after != "Let `x` be 1.\nDepending on `x`:\n"+want {
			t.Errorf("%s: %v\n%s\n%s", answer, err, s.log.String(), after)
		}
	}
	// There is no sentence for a break in the middle, so the blocks stay as they are.
	src = "Let `x` be 1.\nswitch (x) {\n    case 1:\n        if (x > 0) {\n            break;\n        }\n        print(1);\n}\n"
	if after, s, err := talk(t, src); err != ErrStuck || after != src || !strings.Contains(s.log.String(), "Could you fix Line#2") {
		t.Errorf("%v\n%s\n%s", err, s.log.String(), after)
	}
}
