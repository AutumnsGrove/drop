package server

import (
	"errors"
	"net"
	"os"
	"strings"
	"testing"
)

func TestContentDisposition(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{
			"notes.txt",
			`attachment; filename="notes.txt"; filename*=UTF-8''notes.txt`,
		},
		{
			"holiday photos.zip",
			`attachment; filename="holiday photos.zip"; filename*=UTF-8''holiday%20photos.zip`,
		},
		{
			`a"b.txt`,
			`attachment; filename="a_b.txt"; filename*=UTF-8''a%22b.txt`,
		},
		{
			`a;b=c.txt`,
			`attachment; filename="a;b=c.txt"; filename*=UTF-8''a%3Bb%3Dc.txt`,
		},
		{
			"Été (1).jpg",
			`attachment; filename="_t_ (1).jpg"; filename*=UTF-8''%C3%89t%C3%A9%20%281%29.jpg`,
		},
		{
			"line\r\nbreak",
			`attachment; filename="line__break"; filename*=UTF-8''line%0D%0Abreak`,
		},
		{
			"back\\slash",
			`attachment; filename="back_slash"; filename*=UTF-8''back%5Cslash`,
		},
	} {
		if got := contentDisposition(tc.name); got != tc.want {
			t.Errorf("%q\n got %s\nwant %s", tc.name, got, tc.want)
		}
	}
}

func FuzzContentDisposition(f *testing.F) {
	for _, seed := range []string{"notes.txt", "a\"b", "Été.jpg", "a\r\nb", "back\\slash", strings.Repeat("x", 300), ""} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, name string) {
		got := contentDisposition(name)
		if strings.ContainsAny(got, "\r\n") {
			t.Fatalf("%q put a line break in the header: %q", name, got)
		}
		if !strings.HasPrefix(got, `attachment; filename="`) {
			t.Fatalf("%q gave %q", name, got)
		}
		_, encoded, ok := strings.Cut(got, `"; filename*=UTF-8''`)
		if !ok {
			t.Fatalf("%q gave no encoded name: %q", name, got)
		}
		for i := 0; i < len(encoded); {
			c := encoded[i]
			if c == '%' {
				if i+2 >= len(encoded) || !isHex(encoded[i+1]) || !isHex(encoded[i+2]) {
					t.Fatalf("%q put a broken escape in %q", name, got)
				}
				i += 3
				continue
			}
			if !attrChar(c) {
				t.Fatalf("%q left %q unescaped in %q", name, c, got)
			}
			i++
		}
	})
}

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'A' && c <= 'F')
}

func TestDeadlinesAreTimeouts(t *testing.T) {
	stalled := &net.OpError{Op: "read", Err: os.ErrDeadlineExceeded}
	if !isTimeout(stalled) {
		t.Fatal("a connection read deadline was not a timeout")
	}
	if got := bodyError(stalled); !errors.Is(got, os.ErrDeadlineExceeded) || errors.Is(got, errBadRequest) {
		t.Fatalf("bodyError turned a stalled read into %v", got)
	}
	if got := bodyError(errors.New("garbage")); !errors.Is(got, errBadRequest) {
		t.Fatalf("bodyError kept garbage as %v", got)
	}
	if isTimeout(errors.New("garbage")) {
		t.Fatal("garbage counted as a timeout")
	}
}
