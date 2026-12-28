package compiler

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// shape reads a file without looking up any names.
func shape(path, src string) []*Hole {
	b := &book{}
	parse(path, prepareSource(src).lines(path, b), b)
	return b.holes
}

func draft(t *testing.T, src string) *Draft {
	t.Helper()
	d, err := Read(filepath.Join(t.TempDir(), "Main.astr"), &Options{Source: &src})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// Each hole knows where it is, what belongs there and what is there now.
func TestHoles(t *testing.T) {
	for _, c := range []struct {
		src  string
		want []string
	}{
		{"Print .", []string{"1:6-6 value "}},
		{"Print the bill.", []string{"1:7-15 value the bill"}},
		{"Print total and ~x~.", []string{"1:7-12 value total"}},
		{"Print <!-- a --> the <!-- b --> bill.", []string{"1:18-37 value the bill"}},
		{"Let be 3.", []string{"1:5-5 name "}},
		{"If :\n  Print 1.", []string{"1:4-4 condition "}},
		{"If 1 is abov 60, print 1.", []string{"1:4-16 condition 1 is abov 60"}},
		{"Repeat times:\n  Print 1.\n  Print .", []string{"1:8-8 value ", "3:8-8 value "}},
		{"Repeat 3 times:\nPrint 1.", []string{"1:16-16 body "}},
		{"Pritn 1.\nPrint 2.\nStpo.", []string{"1:1-8 instruction Pritn 1", "3:1-5 instruction Stpo"}},
		{"Print \"hello.\nPrint 1.", []string{"1:1-14 instruction Print \"hello."}},
		{"Print \"a\nb\". Print the.", []string{"2:11-14 value the"}},
		// A mistake that takes over the line is asked about once.
		{"Print the to that.", []string{"1:1-18 instruction Print the to that"}},
		// Lines that depend on an unreadable one are not blamed for it.
		{"Pritn 3 times:\n  Print .\nOtherwise:\n  Print .\nPrint .", []string{"1:1-15 instruction Pritn 3 times:", "5:6-6 value "}},
		{"Given ~x~ now:\nReturn ~x~.\n## Examples", []string{"1:1-15 instruction Given ~x~ now:"}},
		{"Given ~x~:\nReturn ~x~.\n## Output Format\n| Field | Type |\n|---|---|\n| a | List |", []string{"6:3-4 name a"}},
		// Names are looked up once the shape is complete.
		{"Print ~total~.\nPrint .", []string{"2:6-6 value "}},
		{"Print ~total~.\nPrint $a + b$.", []string{"1:7-14 meaning total", "2:8-9 meaning a", "2:12-13 meaning b"}},
		{"Let ~x~: Foo? be null.\nPrint $x.y + Nope()$.", []string{"1:10-13 meaning Foo"}},
		{"Print $Nope()$.\nLet ~x~ be the task T.\nPrint ~x~.\nReturn.", []string{"1:8-12 meaning Nope", "2:21-22 meaning T", "4:1-7 instruction Return"}},
		{"# References\n- nope.astr\n- blah\n# Instructions\nPrint ~x~.", []string{"2:1-12 file - nope.astr", "3:1-7 file - blah"}},
	} {
		var got []string
		for _, h := range draft(t, strings.ReplaceAll(c.src, "~", "`")).Holes {
			got = append(got, strings.ReplaceAll(fmt.Sprintf("%d:%d-%d %s %s", h.Start.Line, h.Start.Column, h.End.Column, h.Want, h.Have), "`", "~"))
		}
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s\n got %q\nwant %q", c.src, got, c.want)
		}
	}
}

func TestConflictingLines(t *testing.T) {
	for _, src := range []string{
		"Task: A\n  Return 1.\nTask: A\n  Return 2.",
		"Struct: A\n  - `x`\nStruct: A\n  - `y`",
		"Define `A` as an error.\n\nDefine `A` as an error.",
		"Task: A\n  Return 1.\nLet `A` be 1.",
	} {
		holes := draft(t, src).Holes
		if len(holes) != 1 || holes[0].Want != Choice || holes[0].Start.Line != 3 || holes[0].Other == nil || holes[0].Other.Line != 1 {
			t.Errorf("%s\n got %+v", src, holes)
		}
	}
}

// Complete programs have nothing to ask about, and neither does an empty file.
func TestNoHoles(t *testing.T) {
	files := []string{}
	filepath.WalkDir("../../cmd/astaria/testdata/programs", func(path string, d os.DirEntry, err error) error {
		if err == nil && filepath.Ext(path) == ".astr" && d.Name() != "missing-module.astr" {
			files = append(files, path)
		}
		return err
	})
	if len(files) == 0 {
		t.Fatal("no programs")
	}
	for _, path := range files {
		d, err := Read(path, nil)
		if err != nil || d.Program == nil || len(d.Holes) > 0 {
			t.Errorf("%s: %+v %v", path, d, err)
		}
	}
	if d := draft(t, ""); d.Program == nil || len(d.Holes) > 0 {
		t.Errorf("empty file: %+v", d)
	}
}

// The first hole is the error for callers that cannot ask.
func TestFirstHoleIsTheError(t *testing.T) {
	src := "Print 1.\nPrint .\nPritn 2."
	d := draft(t, src)
	_, err := Compile(filepath.Join(t.TempDir(), "Main.astr"), &Options{Source: &src})
	if len(d.Holes) != 2 || err == nil || err.Error() != d.Holes[0].Err.Error() || d.Holes[0].Start.Line != 2 {
		t.Errorf("%+v: %v", d.Holes, err)
	}
}
