package buildlog

import (
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestWriterRejectsUnmarkedControlSensitiveAndOverlongLines(t *testing.T) {
	var got []string
	w := Writer{Emit: func(s string) { got = append(got, s) }}
	for _, chunk := range []string{"unmarked\n", Prefix + "first", " line\n",
		Prefix + "Authorization: Bearer secret\n", Prefix + "control\x1b ignored\n",
		Prefix + strings.Repeat("x", MaxLine+1) + "\n", Prefix + "final\r\n"} {
		if n, err := io.WriteString(&w, chunk); err != nil || n != len(chunk) {
			t.Fatal(n, err)
		}
	}
	if !reflect.DeepEqual(got, []string{"first line", "final"}) {
		t.Fatal(got)
	}
}
