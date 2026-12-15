package imagestore

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func dataURI(mimeType string, b []byte) string {
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(b)
}

func TestPublishAndGet(t *testing.T) {
	s := New(time.Minute)
	payload := []byte{0xff, 0xd8, 0xff, 0x00, 0x01}

	url := s.Publish(dataURI("image/jpeg", payload))
	if !strings.HasPrefix(url, RoutePrefix) {
		t.Fatalf("Publish() = %q, want prefix %q", url, RoutePrefix)
	}

	data, mimeType, ok := s.Get(strings.TrimPrefix(url, RoutePrefix))
	if !ok {
		t.Fatal("Get() found nothing for a just-published token")
	}
	if mimeType != "image/jpeg" {
		t.Errorf("mimeType = %q, want image/jpeg", mimeType)
	}
	if !bytes.Equal(data, payload) {
		t.Errorf("data = %v, want %v", data, payload)
	}
}

func TestPublishBytesMatchesPublish(t *testing.T) {
	s := New(time.Minute)
	payload := []byte("image")

	if a, b := s.PublishBytes(payload, "image/jpeg"), s.Publish(dataURI("image/jpeg", payload)); a != b {
		t.Errorf("PublishBytes() = %q, Publish() = %q, want the same URL", a, b)
	}
}

func TestPublishSameImageSameURL(t *testing.T) {
	s := New(time.Minute)

	a := s.Publish(dataURI("image/jpeg", []byte("same")))
	b := s.Publish(dataURI("image/jpeg", []byte("same")))
	if a != b {
		t.Errorf("same image published as %q and %q, want one URL", a, b)
	}
	if s.Len() != 1 {
		t.Errorf("store holds %d entries, want 1", s.Len())
	}

	if c := s.Publish(dataURI("image/jpeg", []byte("different"))); c == a {
		t.Errorf("different images share URL %q", c)
	}
}

func TestPublishAgainExtendsExpiry(t *testing.T) {
	now := time.Unix(1_000, 0)
	s := New(time.Minute)
	s.now = func() time.Time { return now }

	src := dataURI("image/jpeg", []byte("x"))
	token := strings.TrimPrefix(s.Publish(src), RoutePrefix)

	now = now.Add(50 * time.Second)
	s.Publish(src)

	now = now.Add(50 * time.Second) // 100s after first publish, 50s after second
	if _, _, ok := s.Get(token); !ok {
		t.Fatal("republished entry expired on its original deadline")
	}
}

func TestPublishPassthrough(t *testing.T) {
	s := New(time.Minute)

	tests := []string{
		"",
		"/image/abc?use_original_image=true",
		"data:image/jpeg,notbase64",
		"data:;base64,AAAA",
		"data:image/jpeg;base64,!!!not-valid!!!",
	}

	for _, src := range tests {
		if got := s.Publish(src); got != src {
			t.Errorf("Publish(%q) = %q, want it unchanged", src, got)
		}
	}

	if s.Len() != 0 {
		t.Errorf("store holds %d entries, want 0", s.Len())
	}
}

func TestExpiry(t *testing.T) {
	now := time.Unix(1_000, 0)
	s := New(time.Minute)
	s.now = func() time.Time { return now }

	url := s.Publish(dataURI("image/png", []byte("x")))
	token := strings.TrimPrefix(url, RoutePrefix)

	now = now.Add(59 * time.Second)
	if _, _, ok := s.Get(token); !ok {
		t.Fatal("entry expired before its TTL")
	}

	now = now.Add(time.Second)
	if _, _, ok := s.Get(token); ok {
		t.Fatal("entry still served at its TTL")
	}
}

func TestPublishSweepsExpired(t *testing.T) {
	now := time.Unix(1_000, 0)
	s := New(time.Minute)
	s.now = func() time.Time { return now }

	s.Publish(dataURI("image/jpeg", []byte("a")))
	s.Publish(dataURI("image/jpeg", []byte("b")))

	now = now.Add(2 * time.Minute)
	s.Publish(dataURI("image/jpeg", []byte("c")))

	if s.Len() != 1 {
		t.Errorf("store holds %d entries after sweep, want 1", s.Len())
	}
}

func TestGetUnknown(t *testing.T) {
	if _, _, ok := New(time.Minute).Get("nope"); ok {
		t.Error("Get() found an unknown token")
	}
}

func TestGetShortensExpiryToGrace(t *testing.T) {
	now := time.Unix(1_000, 0)
	s := New(time.Minute)
	s.grace = 10 * time.Second
	s.now = func() time.Time { return now }

	src := dataURI("image/jpeg", []byte("x"))
	token := strings.TrimPrefix(s.Publish(src), RoutePrefix)

	if _, _, ok := s.Get(token); !ok {
		t.Fatal("first download failed")
	}

	now = now.Add(9 * time.Second)
	if _, _, ok := s.Get(token); !ok {
		t.Fatal("repeat download within the grace period failed")
	}

	// The repeat download must not extend the grace period.
	now = now.Add(time.Second)
	if _, _, ok := s.Get(token); ok {
		t.Fatal("entry still served after the grace period")
	}

	// Republishing resets the expiry to the TTL.
	s.Publish(src)
	now = now.Add(30 * time.Second)
	if _, _, ok := s.Get(token); !ok {
		t.Fatal("republished entry not served")
	}
}

func TestGetNeverExtendsExpiry(t *testing.T) {
	now := time.Unix(1_000, 0)
	s := New(time.Minute)
	s.grace = 10 * time.Second
	s.now = func() time.Time { return now }

	token := strings.TrimPrefix(s.Publish(dataURI("image/jpeg", []byte("x"))), RoutePrefix)

	// Downloaded 5s before the TTL: the grace period would end after it.
	now = now.Add(55 * time.Second)
	if _, _, ok := s.Get(token); !ok {
		t.Fatal("download before the TTL failed")
	}

	now = now.Add(5 * time.Second)
	if _, _, ok := s.Get(token); ok {
		t.Fatal("download extended the entry past its TTL")
	}
}
