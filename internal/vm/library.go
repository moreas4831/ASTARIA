package vm

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	bc "astaria/internal/bytecode"
)

func stringsList(items []string) bc.List {
	out := make(bc.List, len(items))
	for i, s := range items {
		out[i] = s
	}
	return out
}
func list(v any) bc.List {
	switch a := v.(type) {
	case bc.List:
		return a
	case bc.Tuple:
		return bc.List(a)
	}
	fault("TypeError", "Expected a list or tuple.")
	return nil
}

func places(v any) int64 {
	n := integer(v)
	if n < 0 {
		fault("ValueError", "Negative shift.")
	}
	return n
}

func shiftLeft(a, n int64) int64 {
	v := a << places(n)
	if v>>n != a {
		overflow()
	}
	return v
}

func workingFolder(*Machine, *frame, []any) any {
	s, e := os.Getwd()
	ioFailure(e)
	return s
}

func environment(m *Machine, f *frame, args []any) any {
	m.beyondPage("read environment variables")
	f.guard(bc.NoEnv, "reading environment variables")
	if s, ok := os.LookupEnv(asString(args[0])); ok {
		return s
	}
	return nil
}

func layout(args []any) string {
	if len(args) > 1 {
		return asString(args[1])
	}
	return time.RFC3339Nano
}

func parseTime(_ *Machine, _ *frame, args []any) any {
	format := layout(args)
	t, e := time.Parse(format, asString(args[0]))
	if e != nil {
		fault("ValueError", "%v", e)
	}
	return t.UnixMilli()
}

func formatTime(_ *Machine, _ *frame, args []any) any {
	format := layout(args)
	return time.UnixMilli(integer(args[0])).UTC().Format(format)
}

func sleep(m *Machine, _ *frame, args []any) any {
	n := integer(args[0])
	if n < 0 || n > math.MaxInt64/int64(time.Millisecond) {
		fault("ValueError", "Invalid duration.")
	}
	timer := time.NewTimer(time.Duration(n) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-m.operationContext().Done():
		panic(interrupt{})
	}
	return void{}
}

func randomInteger(_ *Machine, _ *frame, args []any) any {
	a, b := integer(args[0]), integer(args[1])
	if b < a {
		fault("ValueError", "Invalid range.")
	}
	width := uint64(b-a) + 1
	if width == 0 {
		return int64(rand.Uint64())
	}
	return a + int64(rand.Uint64N(width))
}

// content skips the byte order mark that Excel and Notepad put before the text.
func content(x any) io.Reader {
	return strings.NewReader(strings.TrimPrefix(asString(x), "\uFEFF"))
}

func parseJSON(_ *Machine, _ *frame, args []any) any {
	d := json.NewDecoder(content(args[0]))
	d.UseNumber()
	v := readJSON(d)
	if _, e := d.Token(); e != io.EOF {
		fault("ValueError", "Unexpected input after JSON.")
	}
	return v
}

func parseCSV(_ *Machine, _ *frame, args []any) any {
	r := csv.NewReader(content(args[0]))
	r.FieldsPerRecord = -1
	rows, e := r.ReadAll()
	if e != nil {
		fault("ValueError", "%v", e)
	}
	var out bc.List
	for _, row := range rows {
		out = append(out, stringsList(row))
	}
	return out
}

func writeCSV(_ *Machine, _ *frame, args []any) any {
	var out strings.Builder
	w := csv.NewWriter(&out)
	for _, row := range list(args[0]) {
		var cells []string
		for _, cell := range list(row) {
			cells = append(cells, asString(cell))
		}
		ioFailure(w.Write(cells))
	}
	w.Flush()
	ioFailure(w.Error())
	return out.String()
}

func expression(pattern any) *regexp.Regexp {
	re, e := regexp.Compile(asString(pattern))
	if e != nil {
		fault("ValueError", "%v", e)
	}
	return re
}

func lookupHost(m *Machine, f *frame, args []any) any {
	m.beyondPage("look up hosts")
	f.guard(bc.NoNetwork, "network access")
	ctx := m.operationContext()
	hosts, e := net.DefaultResolver.LookupHost(ctx, asString(args[0]))
	unlessStopped(ctx, e)
	return stringsList(hosts)
}

// unlessStopped reports a failure, unless it only comes from the program ending.
func unlessStopped(ctx context.Context, e error) {
	if ctx.Err() != nil {
		panic(interrupt{})
	}
	ioFailure(e)
}

func (m *Machine) request(f *frame, method string, args []any) any {
	if m.AllowGET != nil && (method != "GET" || !m.AllowGET(asString(args[0]))) {
		fault("RuntimeError", "Only GET requests to the tutorial community are allowed.")
	}
	f.guard(bc.NoNetwork, "network access")
	var body io.Reader
	if method == "POST" {
		body = strings.NewReader(asString(args[1]))
	}
	ctx := m.operationContext()
	req, e := http.NewRequestWithContext(ctx, method, asString(args[0]), body)
	ioFailure(e)
	if len(args) > 2 {
		req.Header.Set("Content-Type", asString(args[2]))
	}
	client := http.Client{Timeout: 30 * time.Second}
	if m.AllowGET != nil {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		if runtime.GOOS == "js" {
			req.Header.Set("js.fetch:redirect", "error")
			req.Header.Set("js.fetch:credentials", "omit")
		}
	}
	res, e := client.Do(req)
	if e != nil {
		unlessStopped(ctx, e)
	}
	defer res.Body.Close()
	data, e := io.ReadAll(res.Body)
	unlessStopped(ctx, e)
	if !utf8.Valid(data) {
		fault("EncodingError", "Invalid UTF-8 response.")
	}
	return bc.Dict{{Key: "status", Value: int64(res.StatusCode)}, {Key: "body", Value: string(data)}}
}

func readJSON(d *json.Decoder) any {
	token, e := d.Token()
	if e != nil {
		fault("ValueError", "Invalid JSON: %v", e)
	}
	switch x := token.(type) {
	case json.Number:
		if n, e := x.Int64(); e == nil {
			return n
		}
		if !strings.ContainsAny(string(x), ".eE") {
			overflow()
		}
		v, e := x.Float64()
		if e != nil {
			overflow()
		}
		return finite(v)
	case json.Delim:
		var obj bc.Dict
		var arr bc.List
		seen := map[string]int{}
		for d.More() {
			if x == '{' {
				k := asString(readJSON(d))
				v := readJSON(d)
				if i, again := seen[k]; again {
					obj[i].Value = v
				} else {
					seen[k] = len(obj)
					obj = append(obj, bc.Pair{Key: k, Value: v})
				}
			} else {
				arr = append(arr, readJSON(d))
			}
		}
		if _, e := d.Token(); e != nil {
			fault("ValueError", "Invalid JSON: %v", e)
		}
		if x == '{' {
			return obj
		}
		return arr
	}
	return token
}
