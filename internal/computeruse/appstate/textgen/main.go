// Command textgen generates the fixed native text profile from pinned inputs.
// Unicode data terms are in LICENSE.unicode; Swift attribution is in NOTICE.swift.
package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"flag"
	"fmt"
	"go/format"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const swiftCommit = "064859e41d68596f486c5d724401cb370f260409"

type input struct{ name, hash, url string }

var inputs = []input{
	{"UnicodeData.txt", "2e1efc1dcb59c575eedf5ccae60f95229f706ee6d031835247d843c11d96470c", "https://www.unicode.org/Public/17.0.0/ucd/UnicodeData.txt"},
	{"GraphemeBreakProperty.txt", "d6b51d1d2ae5c33b451b7ed994b48f1f4dc62b2272a5831e7fd418514a6bae89", "https://www.unicode.org/Public/17.0.0/ucd/auxiliary/GraphemeBreakProperty.txt"},
	{"emoji-data.txt", "2cb2bb9455cda83e8481541ecf5b6dfda66a3bb89efa3fa7c5297eccf607b72b", "https://www.unicode.org/Public/17.0.0/ucd/emoji/emoji-data.txt"},
	{"Swift-Apple-DerivedCoreProperties.txt", "94b5e79246016f9a2942f2684c26a59d4bded3434362dc0d1b5e2a805aa343ec", "https://raw.githubusercontent.com/swiftlang/swift/" + swiftCommit + "/utils/gen-unicode-data/Data/17/Apple/DerivedCoreProperties.txt"},
}

type entry struct {
	scalar  rune
	ccc     uint8
	mapping []rune
}
type interval struct {
	lo, hi rune
	value  uint8
}

func main() {
	dir := flag.String("input-dir", "", "directory containing pinned source files")
	output := flag.String("output", "native_text_tables.go", "generated Go file")
	fetch := flag.Bool("fetch", false, "explicitly download pinned inputs into input-dir")
	flag.Parse()
	if err := run(*dir, *output, *fetch); err != nil {
		fmt.Fprintln(os.Stderr, "textgen:", err)
		os.Exit(1)
	}
}
func verified(data []byte, want string) error {
	if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != want {
		return fmt.Errorf("sha256 mismatch: got %s, want %s", got, want)
	}
	return nil
}
func run(dir, output string, fetch bool) error {
	if dir == "" {
		return fmt.Errorf("input-dir is required")
	}
	if fetch {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	data := make([][]byte, len(inputs))
	client := http.Client{Timeout: 60 * time.Second}
	for i, in := range inputs {
		path := filepath.Join(dir, in.name)
		var err error
		if fetch {
			resp, e := client.Get(in.url)
			if e != nil {
				return e
			}
			if resp.StatusCode != http.StatusOK {
				resp.Body.Close()
				return fmt.Errorf("fetch %s: %s", in.name, resp.Status)
			}
			data[i], err = io.ReadAll(io.LimitReader(resp.Body, 16<<20))
			resp.Body.Close()
		} else {
			data[i], err = os.ReadFile(path)
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", in.name, err)
		}
		if err = verified(data[i], in.hash); err != nil {
			return fmt.Errorf("%s: %w", in.name, err)
		}
		if fetch {
			if err = atomicWrite(path, data[i]); err != nil {
				return err
			}
		}
	}
	entries, err := parseUnicode(data[0])
	if err != nil {
		return err
	}
	depth, expansion, maxBytes, err := bounds(entries)
	if err != nil {
		return err
	}
	if depth != 4 || expansion != 4 || maxBytes != 12 {
		return fmt.Errorf("profile bounds changed: %d/%d/%d", depth, expansion, maxBytes)
	}
	g, err := parseIntervals(data[1], "gcb")
	if err != nil {
		return err
	}
	seen := [14]bool{}
	for _, v := range g {
		seen[v.value] = true
	}
	for value := 1; value < len(seen); value++ {
		if !seen[value] {
			return fmt.Errorf("missing grapheme property %d", value)
		}
	}
	ep, err := parseIntervals(data[2], "ep")
	if err != nil {
		return err
	}
	consonants, err := parseIntervals(data[3], "consonant")
	if err != nil {
		return err
	}
	out, err := emit(entries, g, ep, consonants)
	if err != nil {
		return err
	}
	return atomicWrite(output, out)
}
func scalar(s string) (rune, error) {
	n, err := strconv.ParseUint(s, 16, 32)
	if err != nil || n > utf8.MaxRune || n >= 0xd800 && n <= 0xdfff {
		return 0, fmt.Errorf("invalid scalar %q", s)
	}
	return rune(n), nil
}
func parseUnicode(data []byte) ([]entry, error) {
	var out []entry
	previous := -1
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		f := strings.Split(sc.Text(), ";")
		if len(f) != 15 {
			return nil, fmt.Errorf("invalid UnicodeData record")
		}
		raw, err := strconv.ParseUint(f[0], 16, 32)
		if err != nil || raw > utf8.MaxRune || int(raw) <= previous {
			return nil, fmt.Errorf("unordered UnicodeData scalar %q", f[0])
		}
		previous = int(raw)
		c, err := strconv.ParseUint(f[3], 10, 8)
		if err != nil {
			return nil, fmt.Errorf("invalid combining class")
		}
		if raw >= 0xd800 && raw <= 0xdfff {
			if f[2] != "Cs" || c != 0 || f[5] != "" {
				return nil, fmt.Errorf("invalid surrogate record")
			}
			continue
		}
		e := entry{scalar: rune(raw), ccc: uint8(c)}
		if f[5] != "" && !strings.HasPrefix(f[5], "<") {
			for _, s := range strings.Fields(f[5]) {
				r, err := scalar(s)
				if err != nil {
					return nil, err
				}
				e.mapping = append(e.mapping, r)
			}
		}
		if e.ccc != 0 || len(e.mapping) != 0 {
			out = append(out, e)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
func bounds(entries []entry) (int, int, int, error) {
	by := make(map[rune]entry, len(entries))
	pool := 0
	for _, e := range entries {
		if _, ok := by[e.scalar]; ok {
			return 0, 0, 0, fmt.Errorf("duplicate canonical scalar")
		}
		if !utf8.ValidRune(e.scalar) || len(e.mapping) > 255 || pool > 65535 {
			return 0, 0, 0, fmt.Errorf("canonical entry overflow")
		}
		by[e.scalar] = e
		pool += len(e.mapping)
	}
	if pool > 65535 {
		return 0, 0, 0, fmt.Errorf("canonical pool overflow")
	}
	visiting := make(map[rune]bool)
	type result struct{ depth, count, bytes int }
	memo := make(map[rune]result)
	var walk func(rune) (result, error)
	walk = func(r rune) (result, error) {
		if !utf8.ValidRune(r) {
			return result{}, fmt.Errorf("invalid decomposition scalar")
		}
		if v, ok := memo[r]; ok {
			return v, nil
		}
		if visiting[r] {
			return result{}, fmt.Errorf("canonical decomposition cycle")
		}
		visiting[r] = true
		defer delete(visiting, r)
		m := by[r].mapping
		if r >= 0xac00 && r <= 0xd7a3 {
			n := int(r) - 0xac00
			m = []rune{rune(0x1100 + n/588), rune(0x1161 + n%588/28)}
			if n%28 != 0 {
				m = append(m, rune(0x11a7+n%28))
			}
		}
		v := result{1, 1, utf8.RuneLen(r)}
		if len(m) != 0 {
			v = result{depth: 1}
			for _, x := range m {
				a, err := walk(x)
				if err != nil {
					return result{}, err
				}
				if a.depth+1 > v.depth {
					v.depth = a.depth + 1
				}
				v.count += a.count
				v.bytes += a.bytes
				if v.depth > 4 || v.count > 4 || v.bytes > 12 {
					return result{}, fmt.Errorf("canonical bound exceeded")
				}
			}
		}
		memo[r] = v
		return v, nil
	}
	d, n, b := 1, 3, 9
	for r := range by {
		v, err := walk(r)
		if err != nil {
			return 0, 0, 0, err
		}
		if v.depth > d {
			d = v.depth
		}
		if v.count > n {
			n = v.count
		}
		if v.bytes > b {
			b = v.bytes
		}
	}
	return d, n, b, nil
}
func parseIntervals(data []byte, kind string) ([]interval, error) {
	names := map[string]uint8{"CR": 1, "LF": 2, "Control": 3, "Extend": 4, "ZWJ": 5, "Regional_Indicator": 6, "Prepend": 7, "SpacingMark": 8, "L": 9, "V": 10, "T": 11, "LV": 12, "LVT": 13}
	var out []interval
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(strings.SplitN(sc.Text(), "#", 2)[0])
		if line == "" {
			continue
		}
		f := strings.Split(line, ";")
		if len(f) < 2 {
			return nil, fmt.Errorf("invalid property record")
		}
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		var value uint8
		switch kind {
		case "gcb":
			value = names[f[1]]
			if value == 0 {
				return nil, fmt.Errorf("unknown grapheme property %q", f[1])
			}
		case "ep":
			if f[1] != "Extended_Pictographic" {
				continue
			}
			value = 1
		case "consonant":
			if len(f) < 3 || f[1] != "InCB" || f[2] != "Consonant" {
				continue
			}
			value = 1
		default:
			return nil, fmt.Errorf("unknown interval kind")
		}
		rs := strings.Split(f[0], "..")
		if len(rs) > 2 {
			return nil, fmt.Errorf("invalid range")
		}
		lo, err := scalar(rs[0])
		if err != nil {
			return nil, err
		}
		hi, err := scalar(rs[len(rs)-1])
		if err != nil {
			return nil, err
		}
		if lo > hi || lo <= 0xdfff && hi >= 0xd800 {
			return nil, fmt.Errorf("invalid range endpoints")
		}
		out = append(out, interval{lo, hi, value})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].lo < out[j].lo })
	if len(out) == 0 {
		return nil, fmt.Errorf("empty property table")
	}
	for i := 1; i < len(out); i++ {
		if out[i].lo <= out[i-1].hi {
			return nil, fmt.Errorf("overlapping property ranges")
		}
	}
	return out, nil
}
func emit(entries []entry, g, ep, consonants []interval) ([]byte, error) {
	var b bytes.Buffer
	fmt.Fprintln(&b, "// Code generated by textgen; DO NOT EDIT.\n// Unicode data: textgen/LICENSE.unicode. Swift policy: textgen/NOTICE.swift.\npackage appstate")
	fmt.Fprintf(&b, "const nativeTextUnicodeVersion = %q\nconst nativeTextSwiftCommit = %q\nconst nativeTextMaxDepth = 4\nconst nativeTextMaxExpansion = 4\nconst nativeTextMaxBytes = 12\n", "17.0.0", swiftCommit)
	for _, in := range inputs {
		fmt.Fprintf(&b, "// %s SHA256 %s\n", in.name, in.hash)
	}
	fmt.Fprintln(&b, "type canonicalEntry struct { scalar rune; offset uint16; length uint8; ccc uint8 }\nvar canonicalEntries = [...]canonicalEntry{")
	offset := 0
	var pool []rune
	for _, e := range entries {
		fmt.Fprintf(&b, "{0x%x,%d,%d,%d},\n", e.scalar, offset, len(e.mapping), e.ccc)
		offset += len(e.mapping)
		pool = append(pool, e.mapping...)
	}
	fmt.Fprintln(&b, "}\nvar canonicalPool = [...]rune{")
	for _, r := range pool {
		fmt.Fprintf(&b, "0x%x,\n", r)
	}
	fmt.Fprintln(&b, "}\ntype graphemeInterval struct {lo,hi rune; value uint8}")
	for i, t := range [][]interval{g, ep, consonants} {
		fmt.Fprintf(&b, "var %s = [...]graphemeInterval{\n", []string{"graphemeIntervals", "pictographicIntervals", "consonantIntervals"}[i])
		for _, v := range t {
			fmt.Fprintf(&b, "{0x%x,0x%x,%d},\n", v.lo, v.hi, v.value)
		}
		fmt.Fprintln(&b, "}")
	}
	return format.Source(b.Bytes())
}
func atomicWrite(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".textgen-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0644); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(name, path)
}
