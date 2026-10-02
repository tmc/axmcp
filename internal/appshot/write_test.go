package appshot

import (
	"bytes"
	"errors"
	"io"
	"testing"
)

type contextWriter struct {
	bytes.Buffer
	limit int
	err   error
}

func (w *contextWriter) Write(p []byte) (int, error) {
	if len(p) > w.limit {
		p = p[:w.limit]
	}
	n, _ := w.Buffer.Write(p)
	return n, w.err
}

type contextStringWriter struct{ *contextWriter }

func (w contextStringWriter) WriteString(s string) (int, error) { return w.Write([]byte(s)) }

// writerOnly hides bytes.Buffer's promoted WriteString method.
type writerOnly struct{ io.Writer }

func TestWriteContextFailures(t *testing.T) {
	failure := errors.New("write failure")
	for _, tc := range []struct {
		name  string
		limit int
		err   error
		want  error
	}{
		{"complete", 32, nil, nil},
		{"short", 3, nil, io.ErrShortWrite},
		{"empty write", 0, nil, io.ErrShortWrite},
		{"writer error", 3, failure, failure},
	} {
		for _, stringWriter := range []bool{false, true} {
			name := tc.name
			if stringWriter {
				name += " string writer"
			}
			t.Run(name, func(t *testing.T) {
				w := &contextWriter{limit: tc.limit, err: tc.err}
				var output io.Writer = writerOnly{w}
				if stringWriter {
					output = contextStringWriter{w}
				}
				err := WriteContext(output, Result{Context: "captured context"})
				if !errors.Is(err, tc.want) {
					t.Fatalf("write error=%v want=%v", err, tc.want)
				}
				want := "captured context"
				if len(want) > tc.limit {
					want = want[:tc.limit]
				}
				if w.String() != want {
					t.Fatalf("written text=%q want=%q", w.String(), want)
				}
			})
		}
	}
}
