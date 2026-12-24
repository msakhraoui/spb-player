package ytmusic

import (
	"strings"
	"testing"
	"time"
)

func TestSAPISIDFromCookie(t *testing.T) {
	cookie := "SID=abc; SAPISID=xyz; __Secure-3PAPISID=other"
	if got := sapisidFromCookie(cookie); got == "" {
		t.Fatal("expected non-empty sapisid")
	}
}

func TestBuildAuthorization(t *testing.T) {
	cookie := "SAPISID=aaa; __Secure-1PAPISID=bbb; __Secure-3PAPISID=ccc"
	hdr, err := BuildAuthorization(cookie, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(hdr, "SAPISIDHASH 1700000000_") ||
		!strings.Contains(hdr, "SAPISID1PHASH 1700000000_") ||
		!strings.Contains(hdr, "SAPISID3PHASH 1700000000_") {
		t.Fatalf("unexpected header: %q", hdr)
	}
}

func TestNormalizeCookie(t *testing.T) {
	raw := `-H 'Cookie: SID=abc; SAPISID=xyz;'`
	got := normalizeCookie(raw)
	if strings.HasPrefix(got, "-H") || strings.HasPrefix(got, "Cookie:") {
		t.Fatalf("did not strip prefix: %q", got)
	}
	if !strings.Contains(got, "SAPISID=xyz") {
		t.Fatalf("lost cookie pairs: %q", got)
	}
}
