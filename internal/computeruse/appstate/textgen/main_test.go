package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func record(scalar, ccc, mapping string) string {
	return strings.Join([]string{scalar, "TEST", "Mn", ccc, "L", mapping, "", "", "", "N", "", "", "", "", ""}, ";") + "\n"
}
func TestParseUnicode(t *testing.T) {
	for _, tt := range []struct {
		name, input string
		wantErr     bool
	}{
		{"canonical", record("00C0", "0", "0041 0300"), false},
		{"compatibility", record("00A0", "0", "<noBreak> 0020"), false},
		{"duplicate", record("0300", "230", "") + record("0300", "230", ""), true},
		{"unordered", record("0301", "230", "") + record("0300", "230", ""), true},
		{"invalid scalar", record("110000", "0", ""), true},
		{"invalid mapped scalar", record("00C0", "0", "D800"), true},
		{"invalid class", record("0300", "256", ""), true},
		{"malformed", "0041;TEST\n", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseUnicode([]byte(tt.input))
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseUnicode error = %v", err)
			}
			if tt.name == "compatibility" && len(got) != 0 {
				t.Fatal("compatibility mapping retained")
			}
		})
	}
}
func TestBoundsRejectInvalidGraph(t *testing.T) {
	poolOverflow := make([]entry, 33000)
	for i := range poolOverflow {
		poolOverflow[i] = entry{scalar: rune(i), mapping: []rune{'a', 'b'}}
	}
	for _, tt := range []struct {
		name    string
		entries []entry
	}{
		{"cycle", []entry{{scalar: 'a', mapping: []rune{'b'}}, {scalar: 'b', mapping: []rune{'a'}}}},
		{"duplicate", []entry{{scalar: 'a'}, {scalar: 'a'}}},
		{"invalid scalar", []entry{{scalar: 0xd800}}},
		{"invalid mapping", []entry{{scalar: 'a', mapping: []rune{0x110000}}}},
		{"length overflow", []entry{{scalar: 'a', mapping: make([]rune, 256)}}},
		{"pool overflow", poolOverflow},
		{"expansion overflow", []entry{{scalar: 'a', mapping: []rune{'b', 'b', 'b', 'b', 'b'}}}},
		{"depth overflow", []entry{{scalar: 'a', mapping: []rune{'b'}}, {scalar: 'b', mapping: []rune{'c'}}, {scalar: 'c', mapping: []rune{'d'}}, {scalar: 'd', mapping: []rune{'e'}}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, _, err := bounds(tt.entries); err == nil {
				t.Fatal("invalid graph accepted")
			}
		})
	}
}
func TestParseIntervals(t *testing.T) {
	for _, tt := range []struct {
		name, kind, input string
		wantErr           bool
	}{
		{"sorted", "gcb", "0300..0301 ; Extend\n000A ; LF\n", false},
		{"duplicate", "gcb", "0300 ; Extend\n0300 ; Extend\n", true},
		{"overlap", "gcb", "0300..0302 ; Extend\n0302 ; Extend\n", true},
		{"reversed", "gcb", "0302..0300 ; Extend\n", true},
		{"surrogate", "gcb", "D7FF..E000 ; Extend\n", true},
		{"unknown property", "gcb", "0300 ; Typo\n", true},
		{"consonant", "consonant", "0915 ; InCB ; Consonant\n094D ; InCB ; Linker\n", false},
		{"empty", "ep", "0300 ; Other\n", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a, err := parseIntervals([]byte(tt.input), tt.kind)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseIntervals error = %v", err)
			}
			if err == nil && tt.name == "sorted" && a[0].lo != 10 {
				t.Fatal("ranges not sorted")
			}
		})
	}
}
func TestVerified(t *testing.T) {
	data := []byte("pinned")
	if err := verified(data, fmt.Sprintf("%x", sha256.Sum256(data))); err != nil {
		t.Fatal(err)
	}
	if err := verified(data, strings.Repeat("0", 64)); err == nil {
		t.Fatal("wrong hash accepted")
	}
}
func TestAtomicWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "table.go")
	if err := atomicWrite(path, []byte("first")); err != nil {
		t.Fatal(err)
	}
	if err := atomicWrite(path, []byte("second")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "second" {
		t.Fatalf("read = %q, %v", data, err)
	}
	if err := atomicWrite(dir, []byte("cannot replace directory")); err == nil {
		t.Fatal("rename failure accepted")
	}
	names, err := os.ReadDir(dir)
	if err != nil || len(names) != 1 {
		t.Fatalf("temporary file left behind: %v, %v", names, err)
	}
}
func TestEmitDeterministic(t *testing.T) {
	entries := []entry{{scalar: 0xc0, mapping: []rune{'A', 0x300}}, {scalar: 0x300, ccc: 230}}
	intervals := []interval{{lo: 10, hi: 10, value: 2}}
	first, err := emit(entries, intervals, intervals, intervals)
	if err != nil {
		t.Fatal(err)
	}
	second, err := emit(entries, intervals, intervals, intervals)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatal("generation is not deterministic")
	}
	if !bytes.Contains(first, []byte("nativeTextSwiftCommit")) {
		t.Fatal("missing profile metadata")
	}
}

func TestRunRejectsHashWithoutReplacingOutput(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "tables.go")
	if err := os.WriteFile(output, []byte("preserved"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "UnicodeData.txt"), []byte("changed source"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := run(dir, output, false); err == nil {
		t.Fatal("incorrect source hash accepted")
	}
	got, err := os.ReadFile(output)
	if err != nil || string(got) != "preserved" {
		t.Fatalf("output changed: %q, %v", got, err)
	}
}
