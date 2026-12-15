// Package imagestore holds encoded images in memory for a limited time,
// each addressed by a token derived from its contents.
package imagestore

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"sync"
	"time"
)

// RoutePrefix is the path images are served from. The token follows it.
const RoutePrefix = "/frame-image/"

// DefaultTTL is how long a published image is kept if it is not downloaded.
const DefaultTTL = 2 * time.Minute

// DownloadGrace is how long an image stays after it has been downloaded.
const DownloadGrace = 10 * time.Second

// CacheControl is the Cache-Control header value for served images.
const CacheControl = "private, max-age=31536000, immutable"

type entry struct {
	data     []byte
	mimeType string
	expires  time.Time
}

// Store is a map of token to image bytes. Entries expire ttl after they are
// published, or grace after they are first downloaded, whichever is sooner.
type Store struct {
	mu      sync.Mutex
	entries map[string]entry
	ttl     time.Duration
	grace   time.Duration
	now     func() time.Time
}

// New returns an empty Store whose entries expire ttl after publishing, or
// DownloadGrace after being downloaded.
func New(ttl time.Duration) *Store {
	return &Store{
		entries: make(map[string]entry),
		ttl:     ttl,
		grace:   DownloadGrace,
		now:     time.Now,
	}
}

var defaultStore = New(DefaultTTL)

// Publish stores the image in a base64 data URI in the default store and
// returns the URL it is served from. See Store.Publish.
func Publish(src string) string {
	return defaultStore.Publish(src)
}

// PublishBytes stores data in the default store. See Store.PublishBytes.
func PublishBytes(data []byte, mimeType string) string {
	return defaultStore.PublishBytes(data, mimeType)
}

// Get returns the bytes and MIME type for token from the default store.
func Get(token string) ([]byte, string, bool) {
	return defaultStore.Get(token)
}

// Publish stores the image in a base64 data URI and returns the URL it is
// served from. The URL is derived from the image bytes, so identical images
// share a URL. Publishing an image that is already stored resets its expiry
// to the TTL. A value that is not a decodable base64 data URI is returned
// unchanged.
func (s *Store) Publish(src string) string {
	mimeType, data, ok := decodeDataURI(src)
	if !ok {
		return src
	}

	return s.PublishBytes(data, mimeType)
}

// PublishBytes stores data and returns the URL it is served from.
func (s *Store) PublishBytes(data []byte, mimeType string) string {
	token := contentToken(data)
	now := s.now()

	s.mu.Lock()
	defer s.mu.Unlock()

	s.sweepLocked(now)

	s.entries[token] = entry{
		data:     data,
		mimeType: mimeType,
		expires:  now.Add(s.ttl),
	}

	return RoutePrefix + token
}

// Get returns the bytes and MIME type stored under token, if present and
// not expired. A successful Get shortens the entry's remaining lifetime to
// at most the grace period.
func (s *Store) Get(token string) ([]byte, string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	e, ok := s.entries[token]
	if !ok {
		return nil, "", false
	}

	now := s.now()
	if !now.Before(e.expires) {
		delete(s.entries, token)
		return nil, "", false
	}

	if graceEnd := now.Add(s.grace); graceEnd.Before(e.expires) {
		e.expires = graceEnd
		s.entries[token] = e
	}

	return e.data, e.mimeType, true
}

// Len returns the number of entries held, including expired ones not yet swept.
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}

// sweepLocked removes expired entries. s.mu must be held.
func (s *Store) sweepLocked(now time.Time) {
	for token, e := range s.entries {
		if !now.Before(e.expires) {
			delete(s.entries, token)
		}
	}
}

// decodeDataURI splits "data:<mime>;base64,<payload>" into its MIME type and
// decoded bytes.
func decodeDataURI(src string) (string, []byte, bool) {
	rest, ok := strings.CutPrefix(src, "data:")
	if !ok {
		return "", nil, false
	}

	meta, payload, ok := strings.Cut(rest, ",")
	if !ok {
		return "", nil, false
	}

	mimeType, ok := strings.CutSuffix(meta, ";base64")
	if !ok || mimeType == "" {
		return "", nil, false
	}

	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", nil, false
	}

	return mimeType, data, true
}

// contentToken returns the hex-encoded first 128 bits of the SHA-256 of data.
func contentToken(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}
