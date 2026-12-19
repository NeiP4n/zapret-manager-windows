package web

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const consoleReleaseBase = "https://github.com/NeiP4n/zapret-manager-windows/releases/download/v"
const consoleMaxSize = 24 << 20
const consoleDownloadAttempts = 3

var consoleVersionPattern = regexp.MustCompile("^[0-9]{1,5}[.][0-9]{1,5}[.][0-9]{1,5}$")

func allowConsoleRedirect(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	switch u.Host {
	case "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		return true
	default:
		return false
	}
}

// A missing companion is the only reason to download. A stale, oversized,
// linked or corrupt local file must never trigger an implicit network retry.
func loadPinnedConsole(ctx context.Context, dir, version string, want [32]byte, transport http.RoundTripper) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	body, err := readConsoleCompanion(dir, want)
	if errors.Is(err, os.ErrNotExist) {
		return fetchPinnedConsole(ctx, version, want, transport)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return body, err
}

func readConsoleCompanion(dir string, want [32]byte) ([]byte, error) {
	path := filepath.Join(dir, "zmc.exe")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, os.ErrNotExist
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > consoleMaxSize {
		return nil, errors.New("не удалось проверить файл zmc.exe рядом с программой")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("не удалось открыть комплектный zmc.exe")
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, errors.New("комплектный zmc.exe изменился во время проверки")
	}
	body, err := io.ReadAll(io.LimitReader(f, consoleMaxSize+1))
	if err != nil || len(body) > consoleMaxSize || sha256.Sum256(body) != want {
		return nil, errors.New("файл zmc.exe рядом с программой не соответствует этой версии. Распакуйте оба файла из одного архива")
	}
	return body, nil
}

func fetchPinnedConsole(ctx context.Context, version string, want [32]byte, transport http.RoundTripper) ([]byte, error) {
	if !consoleVersionPattern.MatchString(version) || want == ([32]byte{}) {
		return nil, errors.New("нет проверенной версии CLI для этой сборки")
	}
	if transport == nil {
		transport = releaseTransport{bootstrap: http.DefaultTransport, proxy: http.ProxyFromEnvironment, resolve: resolveConsoleAsset, roots: x509.SystemCertPool}
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	client := &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 4 || !allowConsoleRedirect(req.URL) {
			return errors.New("недопустимое перенаправление релиза CLI")
		}
		return nil
	}}
	releaseURL := consoleReleaseBase + version + "/zmc.exe"
	requestURL := releaseURL
	var data []byte
	var total int64 = -1
	var etag string
	for attempt := 0; attempt < consoleDownloadAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/octet-stream")
		if len(data) > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", len(data)))
			if etag != "" {
				req.Header.Set("If-Range", etag)
			}
		}
		res, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, errors.New("не удалось скачать CLI из GitHub Releases")
		}
		if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusPartialContent {
			res.Body.Close()
			if res.StatusCode == http.StatusRequestedRangeNotSatisfiable && len(data) > 0 {
				// The asset changed or the server rejected the saved offset. Restart once from the release URL.
				data, total, etag, requestURL = nil, -1, "", releaseURL
				continue
			}
			return nil, fmt.Errorf("CLI для версии %s недоступен в GitHub Releases (HTTP %d)", version, res.StatusCode)
		}
		if res.StatusCode == http.StatusOK {
			data = nil
			total = res.ContentLength
			if total <= 0 {
				total = -1
			}
			etag = ""
			if tags := res.Header.Values("ETag"); len(tags) == 1 && strongReleaseETag(tags[0]) {
				etag = tags[0]
			}
		} else {
			start, end, size, ok := parseConsoleContentRange(res.Header.Get("Content-Range"))
			if !ok || start != int64(len(data)) || size > consoleMaxSize || (total >= 0 && size != total) {
				res.Body.Close()
				return nil, errors.New("не удалось скачать CLI из GitHub Releases (некорректный ответ дозагрузки)")
			}
			if total < 0 {
				total = size
			}
			if wantEnd := size - 1; end != wantEnd {
				res.Body.Close()
				return nil, errors.New("не удалось скачать CLI из GitHub Releases (некорректный диапазон)")
			}
			if tags := res.Header.Values("ETag"); len(tags) == 0 {
				// Keep the original validator only when it was not contradicted.
			} else if len(tags) != 1 || (etag != "" && tags[0] != etag) || !strongReleaseETag(tags[0]) {
				res.Body.Close()
				return nil, errors.New("не удалось скачать CLI из GitHub Releases (файл изменился)")
			} else {
				etag = tags[0]
			}
		}
		if total > consoleMaxSize {
			res.Body.Close()
			return nil, errors.New("файл CLI превышает допустимый размер")
		}
		if res.Request != nil && res.Request.URL != nil {
			requestURL = res.Request.URL.String()
		}
		limit := int64(consoleMaxSize + 1 - len(data))
		if total >= 0 {
			if remaining := total - int64(len(data)); remaining >= 0 && remaining < limit {
				limit = remaining + 1
			}
		}
		chunk, readErr := io.ReadAll(io.LimitReader(res.Body, limit))
		res.Body.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if len(data)+len(chunk) > consoleMaxSize {
			return nil, errors.New("файл CLI превышает допустимый размер")
		}
		data = append(data, chunk...)
		if readErr == nil && (total < 0 || int64(len(data)) == total) {
			if total >= 0 && int64(len(data)) != total {
				return nil, errors.New("не удалось подтвердить контрольную сумму CLI")
			}
			if sha256.Sum256(data) != want {
				return nil, errors.New("не удалось подтвердить контрольную сумму CLI")
			}
			return data, nil
		}
		if total >= 0 && int64(len(data)) >= total {
			return nil, errors.New("не удалось подтвердить контрольную сумму CLI")
		}
		// A throttled or interrupted body is resumed from the verified prefix.
		// The final SHA-256 check stays authoritative.
		if requestURL == releaseURL {
			data, total, etag = nil, -1, ""
		}
	}
	return nil, errors.New("не удалось скачать CLI из GitHub Releases")
}

func strongReleaseETag(s string) bool {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return false
	}
	for i := 1; i < len(s)-1; i++ {
		if s[i] != 0x21 && (s[i] < 0x23 || s[i] == 0x7f) {
			return false
		}
	}
	return true
}

func parseConsoleContentRange(value string) (start, end, size int64, ok bool) {
	unit, span, found := strings.Cut(strings.TrimSpace(value), " ")
	if !found || !strings.EqualFold(unit, "bytes") {
		return 0, 0, 0, false
	}
	rangePart, totalPart, found := strings.Cut(span, "/")
	if !found || totalPart == "*" {
		return 0, 0, 0, false
	}
	first, last, found := strings.Cut(rangePart, "-")
	if !found {
		return 0, 0, 0, false
	}
	start, err1 := strconv.ParseInt(first, 10, 64)
	end, err2 := strconv.ParseInt(last, 10, 64)
	size, err3 := strconv.ParseInt(totalPart, 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || start < 0 || end < start || size <= 0 || end >= size {
		return 0, 0, 0, false
	}
	return start, end, size, true
}
