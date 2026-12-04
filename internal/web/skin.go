package web

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

func osxPS(script string) (string, error) { return osx.PS(nil, 15e9, script) }

// User images for UI skins (e.g. the ULTRAKILL skin's background, portrait and rank art). They are
// supplied by the user and stay on this PC in %ProgramData%\ZapretManager\skins\<skin>\.
// Slots declared with a Builtin (skin_slots.go) additionally ship a
// default inside the binary — see skin_builtin.go (1.3.16).

var (
	skinRx = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)
	imgExt = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp", "image/gif": ".gif"}
)

func skinDir(skin string) string { return app.P("skins", skin) }

func slotOK(skin, slot string) bool {
	_, ok := slotDecl(skin, slot)
	return ok
}

func slotFile(skin, slot string) string {
	d, ok := skinDecl(skin)
	if !ok {
		return ""
	}
	for _, ext := range d.Formats {
		p := filepath.Join(skinDir(skin), slot+ext)
		if app.Exists(p) {
			return p
		}
	}
	return ""
}

// skinHandler serves /skin/<skin>/<slot> (auth required, same as the panel).
// The user's own file wins; a slot with a shipped builtin (1.3.16)
// falls back to the embedded default art, so the endpoint answers
// on a clean install too.
func skinHandler(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/skin/"), "/")
	if len(parts) != 2 || !skinRx.MatchString(parts[0]) || !slotOK(parts[0], parts[1]) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	if p := slotFile(parts[0], parts[1]); p != "" {
		http.ServeFile(w, r, p)
		return
	}
	if b, ok := builtinSlotArt(parts[0], parts[1]); ok {
		w.Header().Set("Content-Type", builtinContentType(parts[0], parts[1]))
		_, _ = w.Write(b)
		return
	}
	http.NotFound(w, r)
}

func registerSkin() {
	reg("skin_list", func(ctx context.Context, a Args) (any, error) {
		skin := a.S("skin")
		d, _ := skinDecl(skin)
		slots := []M{}
		have := map[string]bool{}
		for _, s := range d.Slots {
			slots = append(slots, M{"id": s.ID, "label": s.Label, "kind": s.Kind})
			have[s.ID] = slotArtPresent(skin, s.ID)
		}
		return M{"slots": slots, "have": have}, nil
	})
	reg("skin_upload", func(ctx context.Context, a Args) (any, error) {
		skin, slot, data := a.S("skin"), a.S("slot"), a.S("data")
		if !slotOK(skin, slot) {
			return nil, fmt.Errorf("неизвестный слот")
		}
		i := strings.Index(data, ";base64,")
		if !strings.HasPrefix(data, "data:") || i < 0 {
			return nil, fmt.Errorf("ожидается картинка")
		}
		ext, ok := imgExt[data[5:i]]
		if !ok {
			return nil, fmt.Errorf("нужна картинка PNG, JPG, WEBP или GIF")
		}
		b, err := base64.StdEncoding.DecodeString(data[i+8:])
		if err != nil || len(b) > 6<<20 {
			return nil, fmt.Errorf("картинка повреждена или больше 6 МБ")
		}
		if old := slotFile(skin, slot); old != "" {
			_ = os.Remove(old)
		}
		if err := app.WriteFileAtomic(filepath.Join(skinDir(skin), slot+ext), b); err != nil {
			return nil, err
		}
		clearActiveStylePreset()
		return nil, nil
	})
	reg("skin_steam_import", func(ctx context.Context, a Args) (any, error) {
		d, err := steamSkinDecl(a.S("skin"))
		if err != nil {
			return nil, err
		}
		n, err := importSteamArt(d)
		if err == nil && n > 0 {
			clearActiveStylePreset()
		}
		return M{"imported": n}, err
	})
	reg("skin_steam_cdn", func(ctx context.Context, a Args) (any, error) {
		d, err := steamSkinDecl(a.S("skin"))
		if err != nil {
			return nil, err
		}
		// official store art of the game, fetched on the user's PC only (never shipped in the repo)
		base := "https://cdn.cloudflare.steamstatic.com/steam/apps/" + d.SteamAppID + "/"
		n := 0
		var last error
		for _, s := range d.Slots {
			if s.SteamCDN == "" {
				continue
			}
			b, err := app.Fetch(ctx, base+s.SteamCDN, 40e9)
			if err != nil || len(b) < 1000 {
				last = err
				continue
			}
			if old := slotFile(d.ID, s.ID); old != "" {
				_ = os.Remove(old)
			}
			if app.WriteFileAtomic(filepath.Join(skinDir(d.ID), s.ID+filepath.Ext(s.SteamCDN)), b) == nil {
				n++
			}
		}
		if n == 0 {
			return nil, fmt.Errorf("не удалось скачать арты из Steam: %v", last)
		}
		clearActiveStylePreset()
		return M{"imported": n}, nil
	})
	reg("skin_remove", func(ctx context.Context, a Args) (any, error) {
		if !slotOK(a.S("skin"), a.S("slot")) {
			return nil, fmt.Errorf("неизвестный слот")
		}
		if p := slotFile(a.S("skin"), a.S("slot")); p != "" {
			_ = os.Remove(p)
		}
		clearActiveStylePreset()
		return nil, nil
	})
}

// steamSkinDecl resolves the skin whose slots are filled from Steam: the
// skin must be declared and carry a Steam app id (its official library art
// is cached locally by the user's own Steam).
func steamSkinDecl(skin string) (SkinDecl, error) {
	d, ok := skinDecl(skin)
	if !ok || d.SteamAppID == "" {
		return SkinDecl{}, fmt.Errorf("у скина «%s» нет артов в Steam", skin)
	}
	return d, nil
}

func steamRoots() []string {
	var roots []string
	if out, err := osxPS(`(Get-ItemProperty 'HKCU:\Software\Valve\Steam' -EA SilentlyContinue).SteamPath; (Get-ItemProperty 'HKLM:\SOFTWARE\WOW6432Node\Valve\Steam' -EA SilentlyContinue).InstallPath`); err == nil {
		for _, l := range strings.Split(out, "\n") {
			if l = strings.TrimSpace(l); l != "" {
				roots = append(roots, filepath.FromSlash(l))
			}
		}
	}
	if h, err := os.UserHomeDir(); err == nil { // dev mode on Linux
		roots = append(roots, filepath.Join(h, ".steam", "steam"), filepath.Join(h, ".local", "share", "Steam"))
	}
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		if v := os.Getenv(env); v != "" {
			roots = append(roots, filepath.Join(v, "Steam"))
		}
	}
	return roots
}

// importSteamArt copies the skin's declared library art from the local
// Steam cache (both the old flat and the new per-app folder layout) into
// the skin slots. Which file names belong to which slot is declaration
// data (SkinSlotDecl.SteamCache), not code.
func importSteamArt(d SkinDecl) (int, error) {
	n := 0
	for _, root := range steamRoots() {
		cache := filepath.Join(root, "appcache", "librarycache")
		if !app.Exists(cache) {
			continue
		}
		for _, s := range d.Slots {
			for _, name := range s.SteamCache {
				cands := []string{filepath.Join(cache, d.SteamAppID+"_"+name), filepath.Join(cache, d.SteamAppID, name)}
				if sub, _ := filepath.Glob(filepath.Join(cache, d.SteamAppID, "*", name)); len(sub) > 0 {
					cands = append(cands, sub...)
				}
				found := false
				for _, c := range cands {
					if b, err := os.ReadFile(c); err == nil && len(b) > 0 {
						if old := slotFile(d.ID, s.ID); old != "" {
							_ = os.Remove(old)
						}
						_ = app.WriteFileAtomic(filepath.Join(skinDir(d.ID), s.ID+filepath.Ext(c)), b)
						n++
						found = true
						break
					}
				}
				if found {
					break
				}
			}
		}
		if n > 0 {
			return n, nil
		}
	}
	return 0, fmt.Errorf("арты %s не найдены в кэше Steam — откройте игру в библиотеке Steam (чтобы он скачал обложки) или загрузите картинки вручную", d.Name)
}
