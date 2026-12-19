package web

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

type fakeConsoleTransport func(*http.Request) (*http.Response, error)

func (f fakeConsoleTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestConsoleReleaseTrust(t *testing.T) {
	body := "fixture"
	expected := sha256.Sum256([]byte(body))
	tests := []struct {
		name           string
		tries          int
		status         int
		body, redirect string
		wantErr        bool
	}{
		{"matching", 1, 200, body, "", false},
		{"wrong digest", 1, 200, "wrong", "", true},
		{"wrong media status", 1, 404, body, "", true},
		{"private redirect", 1, 302, "", "http://127.0.0.1/payload", true},
		{"foreign redirect", 1, 302, "", "https://example.com/zmc.exe", true},
		{"official asset", 2, 302, body, "https://release-assets.githubusercontent.com/payload", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			count := 0
			transport := fakeConsoleTransport(func(r *http.Request) (*http.Response, error) {
				count++
				if count == 1 && r.URL.String() != "https://github.com/NeiP4n/zapret-manager-windows/releases/download/v1.3.20/zmc.exe" {
					t.Fatal(r.URL)
				}
				code := tt.status
				headers := http.Header{}
				if count == 1 && tt.redirect != "" {
					headers.Set("Location", tt.redirect)
				}
				if count == 2 {
					code = 200
				}
				return &http.Response{StatusCode: code, Header: headers, Body: io.NopCloser(strings.NewReader(tt.body)), Request: r}, nil
			})
			b, err := fetchPinnedConsole(context.Background(), "1.3.20", expected, transport)
			if (err != nil) != tt.wantErr || count != tt.tries || (!tt.wantErr && string(b) != body) {
				t.Fatalf("calls=%d bytes=%q error=%v", count, b, err)
			}
		})
	}
	if _, err := fetchPinnedConsole(context.Background(), "../x", expected, fakeConsoleTransport(func(*http.Request) (*http.Response, error) { t.Fatal("invalid version requested"); return nil, nil })); err == nil {
		t.Fatal("bad tag accepted")
	}
}

type interruptedConsoleBody struct {
	data []byte
}

func (r *interruptedConsoleBody) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	if len(r.data) == 0 {
		return n, io.ErrUnexpectedEOF
	}
	return n, nil
}

func (r *interruptedConsoleBody) Close() error { return nil }

func TestConsoleReleaseResumeAfterInterruption(t *testing.T) {
	const body = "verified resumable release fixture payload"
	const asset = "https://release-assets.githubusercontent.com/payload"
	const half = len(body) / 2
	want := sha256.Sum256([]byte(body))
	var calls []string
	transport := fakeConsoleTransport(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.String()+"|"+r.Header.Get("Range")+"|"+r.Header.Get("If-Range"))
		switch len(calls) {
		case 1:
			if r.URL.String() != consoleReleaseBase+"1.3.21/zmc.exe" {
				t.Fatalf("unexpected release request: %s", r.URL)
			}
			return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {asset}}, Body: http.NoBody, Request: r}, nil
		case 2:
			if r.URL.String() != asset || r.Header.Get("Range") != "" {
				t.Fatalf("unexpected first asset request: %s %v", r.URL, r.Header)
			}
			return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(body)), Header: http.Header{"Etag": {`"v1"`}}, Body: &interruptedConsoleBody{data: []byte(body[:half])}, Request: r}, nil
		case 3:
			if r.URL.String() != asset || r.Header.Get("Range") != "bytes="+strconv.Itoa(half)+"-" || r.Header.Get("If-Range") != `"v1"` {
				t.Fatalf("unexpected resume request: %s %v", r.URL, r.Header)
			}
			return &http.Response{StatusCode: http.StatusPartialContent, ContentLength: int64(len(body) - half), Header: http.Header{
				"Etag":          {`"v1"`},
				"Content-Range": {fmt.Sprintf("bytes %d-%d/%d", half, len(body)-1, len(body))},
			}, Body: io.NopCloser(strings.NewReader(body[half:])), Request: r}, nil
		default:
			t.Fatalf("unexpected extra request: %s", r.URL)
			return nil, nil
		}
	})
	got, err := fetchPinnedConsole(context.Background(), "1.3.21", want, transport)
	if err != nil || string(got) != body || len(calls) != 3 {
		t.Fatalf("resume failed: bytes=%q calls=%d error=%v", got, len(calls), err)
	}
}
