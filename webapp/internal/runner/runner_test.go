package runner

import (
	"reflect"
	"testing"
	"unicode/utf8"
)

func TestSplitArgs(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"   ", nil},
		{"-v -count=1", []string{"-v", "-count=1"}},
		{`-run "TestAdd Two"`, []string{"-run", "TestAdd Two"}},
		{"-msg 'hello world'", []string{"-msg", "hello world"}},
		{`-name "a b" -empty ""`, []string{"-name", "a b", "-empty", ""}},
		{"  spaced\targs\n", []string{"spaced", "args"}},
		{`back\ slash`, []string{"back slash"}},
		{`"escaped \"quote\""`, []string{`escaped "quote"`}},
		{"single'inside double'", []string{"singleinside double"}},
		{`"中文 参数" 第二个`, []string{"中文 参数", "第二个"}},
	}
	for _, c := range cases {
		got, err := SplitArgs(c.in)
		if err != nil {
			t.Errorf("SplitArgs(%q) unexpected error: %v", c.in, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("SplitArgs(%q) = %#v, want %#v", c.in, got, c.want)
		}
	}
	// Unterminated quotes are reported, never silently accepted.
	for _, bad := range []string{`"unclosed`, `'unclosed`, `-x "a b`} {
		if _, err := SplitArgs(bad); err == nil {
			t.Errorf("SplitArgs(%q) should return an error for an unterminated quote", bad)
		}
	}
	// A quote of the other kind inside quotes is an ordinary character.
	if got, err := SplitArgs(`"a 'b'"`); err != nil || !reflect.DeepEqual(got, []string{"a 'b'"}) {
		t.Errorf(`SplitArgs("\"a 'b'\"") = %#v, %v`, got, err)
	}
}

func TestBuildArgs(t *testing.T) {
	cases := []struct {
		kind Kind
		args []string
		want []string
		ok   bool
	}{
		{KindRun, nil, []string{"run", "."}, true},
		{KindRun, []string{"-mode", "x"}, []string{"run", ".", "-mode", "x"}, true},
		{KindTest, nil, []string{"test", "-count=1", "./..."}, true},
		{KindTest, []string{"-run", "TestA", "-v"}, []string{"test", "-count=1", "./...", "-run", "TestA", "-v"}, true},
		{KindVet, nil, []string{"vet", "./..."}, true},
		{KindVet, []string{"-x"}, nil, false},
		{KindDebug, nil, nil, false},
		{"shell", nil, nil, false},
	}
	for _, c := range cases {
		got, err := buildArgs(c.kind, c.args)
		if c.ok {
			if err != nil || !reflect.DeepEqual(got, c.want) {
				t.Errorf("buildArgs(%q, %v) = %v, %v; want %v", c.kind, c.args, got, err, c.want)
			}
		} else if err == nil {
			t.Errorf("buildArgs(%q, %v) unexpectedly succeeded with %v", c.kind, c.args, got)
		}
	}
}

func TestCompleteRunesNeverSplitsCharacters(t *testing.T) {
	full := []byte("a中b✅")
	if n := completeRunes(full); n != len(full) {
		t.Fatalf("completeRunes(valid) = %d, want %d", n, len(full))
	}
	// "a中b✅" is 1 + 3 + 1 + 3 bytes. Chop at every byte boundary inside the
	// multi-byte characters and expect only the complete-rune prefix to be
	// emitted: a | a | a | a中 | a中b | a中b | a中b | full.
	want := map[int]int{1: 1, 2: 1, 3: 1, 4: 4, 5: 5, 6: 5, 7: 5}
	for cut, wantN := range want {
		prefix := full[:cut]
		n := completeRunes(prefix)
		if n != wantN {
			t.Errorf("cut %d: completeRunes = %d, want %d", cut, n, wantN)
		}
		if n > len(prefix) {
			t.Fatalf("cut %d: n=%d beyond prefix", cut, n)
		}
		// The prefix we emit must be valid UTF-8 and never end mid-rune.
		if emitted := prefix[:n]; !utf8.Valid(emitted) {
			t.Errorf("cut %d: emitted %q is not valid UTF-8", cut, emitted)
		}
	}
}
