package app

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var UA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) ZapretManager/" + Version

var (
	GHRaw  = "https://raw.githubusercontent.com"
	GHMain = "https://github.com"
)

// Mirrors are GitHub proxies the user can switch to when github is throttled
// (Windows analogue of the router's package-feed mirror switch).
var Mirrors = []struct{ ID, Name, Prefix string }{
	{"direct", "Напрямую (GitHub)", ""},
	{"ghproxy", "gh-proxy.org", "https://gh-proxy.org/"},
	{"ghfast", "ghfast.top", "https://ghfast.top/"},
	// gh.llkk.cc removed in П12: the mirror is dead (connection fails
	// outright, checked 2026-12-01; gh-proxy.org and ghfast.top answer).
}

// Mirrored rewrites github URLs through the selected mirror.
func Mirrored(u string) string {
	pre := S().Mirror
	if pre == "" {
		return u
	}
	if strings.HasPrefix(u, "https://github.com/") || strings.HasPrefix(u, "https://raw.githubusercontent.com/") ||
		strings.HasPrefix(u, "https://objects.githubusercontent.com/") {
		return pre + u
	}
	return u
}

// Offline disables all downloads (tests).
var Offline = os.Getenv("ZM_OFFLINE") != ""

var errOffline = fmt.Errorf("offline")

func newReq(ctx context.Context, method, u string) (*http.Request, error) {
	r, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", UA)
	return r, nil
}

// Fetch downloads a URL into memory (small files: lists, configs,
// versions). Since 1.3.16 it walks the fallback paths like every
// other download in the program (see fetch.go): until then this was
// the last fetcher on the bare default client — no transport
// timeouts of its own, no second path when the direct road died.
// The caller's timeout now budgets EACH path (a dead path usually
// fails in milliseconds; the budget only bites on a true stall).
// Errors come back classified — the URL is stripped, as with the
// subscription fetcher.
func Fetch(ctx context.Context, u string, timeout time.Duration) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if Offline {
		return nil, errOffline
	}
	mu := Mirrored(u)
	var body []byte
	_, err := WalkPaths(ctx, mu, PathBudgets{Direct: timeout, DoH: timeout, SOCKS: timeout},
		PathNotes{}, nil, func(c context.Context, client *http.Client, _ PathKind) (FailClass, error) {
			req, err := newReq(c, "GET", mu)
			if err != nil {
				return ClassAnswered, err
			}
			resp, err := client.Do(req)
			if err != nil {
				f := ClassifyError(err)
				return f.Class, f
			}
			defer resp.Body.Close()
			if resp.StatusCode != 200 {
				return ClassAnswered, fmt.Errorf("HTTP %d", resp.StatusCode)
			}
			b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20+1))
			if err != nil {
				return ClassTransport, &Fail{Next: true, Class: ClassTransport, Err: err}
			}
			if len(b) > 64<<20 {
				return ClassAnswered, fmt.Errorf("ответ больше 64 МБ, обрезанная копия не принимается")
			}
			body = b
			return ClassAnswered, nil
		})
	if err != nil {
		return nil, err
	}
	return body, nil
}

// FetchText fetches and rejects HTML error pages (router: grep -qi '<html').
func FetchText(ctx context.Context, u string, timeout time.Duration) (string, error) {
	b, err := Fetch(ctx, u, timeout)
	if err != nil {
		return "", err
	}
	head := strings.ToLower(string(b[:min(len(b), 512)]))
	if strings.Contains(head, "<html") || strings.Contains(head, "<!doctype") {
		return "", fmt.Errorf("вместо файла пришла веб-страница")
	}
	return strings.ReplaceAll(string(b), "\r", ""), nil
}

// Download saves a URL to dst. The direct path gets `attempts` tries
// (router: wget in a 5-attempt loop); when the connection itself is
// dead the walk continues over the fallback paths (1.3.16, see
// fetch.go) with one try each — before 1.3.16 components had only the
// direct road, with a 10-minute timeout per try, and a stalled server
// left installs hanging on "Скачиваем…" for tens of minutes. Every
// try is now bounded by DownloadAttemptTimeout and the hardened
// client's header timeout, and the final error says what happened
// and what to do.
func Download(ctx context.Context, u, dst string, attempts int, j *Job) error {
	if attempts < 1 {
		attempts = 1
	}
	if Offline {
		return errOffline
	}
	mu := Mirrored(u)
	note := func(format string, a ...any) {
		if j != nil {
			j.Say(format, a...)
		} else {
			Logf(format, a...)
		}
	}
	var last error
	done := false
	class, walkErr := WalkPaths(ctx, mu, PathBudgets{}, PathNotes{
		ToDoH:   "==> Скачивание напрямую не удалось — пробуем через зашифрованный DNS",
		ToSOCKS: "==> Пробуем скачать через ByeDPI",
	}, note, func(c context.Context, client *http.Client, path PathKind) (FailClass, error) {
		tries := 1
		if path == PathDirect {
			tries = attempts
		}
		for i := 1; i <= tries; i++ {
			if c.Err() != nil {
				return ClassTransport, c.Err()
			}
			err := downloadOnce(c, client, mu, dst)
			if err == nil {
				done = true
				return ClassAnswered, nil
			}
			f, ok := err.(*Fail)
			if !ok {
				return ClassAnswered, err
			}
			last = f.Err
			if f.Class == ClassAnswered {
				return ClassAnswered, f
			}
			if i < tries {
				if j != nil {
					j.Say("!! Попытка %d из %d: %v", i, tries, f.Err)
				}
				select {
				case <-c.Done():
					return ClassTransport, c.Err()
				case <-time.After(time.Duration(i) * time.Second):
				}
			}
		}
		return ClassTransport, last
	})
	if done {
		return nil
	}
	if last == nil {
		last = walkErr
	}
	if class == ClassAnswered {
		return fmt.Errorf("не удалось скачать %s: %v", u, last)
	}
	return fmt.Errorf("не удалось скачать %s: соединение обрывается на всех путях (%v). Проверьте интернет и попробуйте ещё раз", u, last)
}

// downloadOnce is a single bounded download attempt over one path's
// client; failures come back classified (see fetch.go).
func downloadOnce(ctx context.Context, client *http.Client, u, dst string) error {
	c, cancel := context.WithTimeout(ctx, DownloadAttemptTimeout)
	defer cancel()
	req, err := newReq(c, "GET", u)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return ClassifyError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return &Fail{Class: ClassAnswered, Err: fmt.Errorf("HTTP %d", resp.StatusCode)}
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(dst), ".part-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	n, err := io.Copy(f, resp.Body)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return &Fail{Next: true, Class: ClassTransport, Err: err}
	}
	if resp.ContentLength > 0 && n != resp.ContentLength {
		return &Fail{Next: true, Class: ClassTransport, Err: fmt.Errorf("файл скачан не целиком")}
	}
	return os.Rename(tmp, dst)
}

// LatestTag resolves a repo's latest release tag through the /releases/latest redirect
// (no GitHub API, so no rate limits — same trick as the router backend).
// Since 1.3.16 the check walks the fallback paths too: a dead direct
// road used to leave every component on its pinned fallback version
// ("Не удалось определить версию") even when the net was fine through
// another path. Any failure still returns "" — callers fall back to
// their pinned versions, exactly as before.
func LatestTag(ctx context.Context, repo string) string {
	u := Mirrored(GHMain + "/" + repo + "/releases/latest")
	var tag string
	_, _ = WalkPaths(ctxOr(ctx), u, PathBudgets{
		Direct: LatestTagDirectBudget,
		DoH:    LatestTagFallbackBudget,
		SOCKS:  LatestTagFallbackBudget,
	}, PathNotes{}, nil, func(c context.Context, client *http.Client, _ PathKind) (FailClass, error) {
		req, err := newReq(c, "HEAD", u)
		if err != nil {
			return ClassAnswered, err
		}
		cl := *client
		cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		resp, err := cl.Do(req)
		if err != nil {
			f := ClassifyError(err)
			return f.Class, f
		}
		defer resp.Body.Close()
		loc := resp.Header.Get("Location")
		if i := strings.LastIndex(loc, "/tag/"); i >= 0 {
			tag = loc[i+5:]
			return ClassAnswered, nil
		}
		return ClassAnswered, fmt.Errorf("сервер не вернул версию")
	})
	return tag
}

func ctxOr(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// insideDir reports whether out stays inside dst. The check must be
// separator-aware (bughunt 1.3.9/3): a bare prefix match lets an
// archive entry "../mihomo2/evil.exe" pass for dst "…\tools\mihomo"
// — the cleaned paths share the prefix while pointing at a SIBLING
// folder. Component archives also arrive via third-party mirrors,
// so a substituted archive must not write outside its own folder.
func insideDir(dst, out string) bool {
	d := filepath.Clean(dst)
	o := filepath.Clean(out)
	return o == d || strings.HasPrefix(o, d+string(os.PathSeparator))
}

// Unzip extracts files from a zip. keep(name) returns the destination path relative to dst
// ("" skips the entry); nil keeps everything as-is.
func Unzip(src, dst string, keep func(name string) string) (int, error) {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return 0, err
	}
	defer zr.Close()
	n := 0
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		rel := f.Name
		if keep != nil {
			rel = keep(f.Name)
			if rel == "" {
				continue
			}
		}
		out := filepath.Join(dst, filepath.FromSlash(rel))
		if !insideDir(dst, out) {
			continue
		}
		if err := extractZipFile(f, out); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func extractZipFile(f *zip.File, out string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	w, err := os.CreateTemp(filepath.Dir(out), ".zmtmp-*")
	if err != nil {
		return err
	}
	tmp := w.Name()
	defer os.Remove(tmp)
	if _, err := io.Copy(w, rc); err != nil {
		w.Close()
		return err
	}
	if err := w.Sync(); err != nil {
		w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, out)
}

// UnTarGz extracts a .tgz into dst (used for the metacubexd web UI).
func UnTarGz(src, dst string, strip int) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		parts := strings.Split(strings.TrimPrefix(h.Name, "./"), "/")
		if len(parts) <= strip {
			continue
		}
		rel := filepath.Join(parts[strip:]...)
		out := filepath.Join(dst, rel)
		if !insideDir(dst, out) {
			continue
		}
		switch h.Typeflag {
		case tar.TypeDir:
			_ = os.MkdirAll(out, 0o755)
		case tar.TypeReg:
			_ = os.MkdirAll(filepath.Dir(out), 0o755)
			w, err := os.Create(out)
			if err != nil {
				return err
			}
			_, err = io.Copy(w, tr)
			w.Close()
			if err != nil {
				return err
			}
		}
	}
}

// CopyFile copies src to dst.
func CopyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return WriteFileAtomic(dst, b)
}
