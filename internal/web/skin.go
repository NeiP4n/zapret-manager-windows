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
	imgExt = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif"}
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
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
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
		app.AppearanceMu.Lock()
		defer app.AppearanceMu.Unlock()
		skin := a.S("skin")
		d, _ := skinDecl(skin)
		slots := []M{}
		have := map[string]bool{}
		for _, s := range d.Slots {
			slots = append(slots, M{"id": s.ID, "label": s.Label, "kind": s.Kind})
			have[s.ID] = slotArtPresent(skin, s.ID)
		}
		snapshot, err := currentAppearanceLocked()
		if err != nil {
			return nil, err
		}
		return M{"slots": slots, "have": have, "appearance": appearanceMap(snapshot)}, nil
	})
	reg("skin_upload", func(ctx context.Context, a Args) (any, error) {
		expected := appearanceExpected(a)
		if err := appearancePrecheck(expected); err != nil {
			return nil, err
		}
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
			return nil, fmt.Errorf("нужна картинка PNG, JPG или GIF")
		}
		b, err := base64.StdEncoding.DecodeString(data[i+8:])
		if err != nil || len(b) > 6<<20 {
			return nil, fmt.Errorf("картинка повреждена или больше 6 МБ")
		}
		if err := mutateSlotExpected(skin, slot, slot+ext, b, expected); err != nil {
			return nil, err
		}
		snap, err := appearanceSnapshot()
		if err != nil {
			return nil, err
		}
		return M{"appearance": snap}, nil
	})
	reg("skin_steam_import", func(ctx context.Context, a Args) (any, error) {
		expected := appearanceExpected(a)
		if err := appearancePrecheck(expected); err != nil {
			return nil, err
		}
		d, err := steamSkinDecl(a.S("skin"))
		if err != nil {
			return nil, err
		}
		n, err := importSteamArt(d, expected)
		if err != nil {
			return nil, err
		}
		snap, err := appearanceSnapshot()
		if err != nil {
			return nil, err
		}
		return M{"imported": n, "appearance": snap}, nil
	})
	reg("skin_steam_cdn", func(ctx context.Context, a Args) (any, error) {
		expected := appearanceExpected(a)
		if err := appearancePrecheck(expected); err != nil {
			return nil, err
		}
		d, err := steamSkinDecl(a.S("skin"))
		if err != nil {
			return nil, err
		}
		// official store art of the game, fetched on the user's PC only (never shipped in the repo)
		base := "https://cdn.cloudflare.steamstatic.com/steam/apps/" + d.SteamAppID + "/"
		// Network I/O is outside the lock. Commit the entire prepared
		// batch under the lock against the then-current appearance.
		var art []preparedArt
		for _, s := range d.Slots {
			if s.SteamCDN == "" {
				continue
			}
			b, err := app.Fetch(ctx, base+s.SteamCDN, 40e9)
			if err != nil {
				return nil, fmt.Errorf("не удалось скачать %s: %w", s.ID, err)
			}
			fn := s.ID + filepath.Ext(s.SteamCDN)
			if err := validateSlotImage(fn, b); err != nil {
				return nil, err
			}
			art = append(art, preparedArt{slot: s.ID, name: fn, data: b})
		}
		n, err := commitArtBatchExpected(d.ID, art, expected)
		if err != nil {
			return nil, err
		}
		snap, err := appearanceSnapshot()
		if err != nil {
			return nil, err
		}
		return M{"imported": n, "appearance": snap}, nil
	})
	reg("skin_remove", func(ctx context.Context, a Args) (any, error) {
		expected := appearanceExpected(a)
		if err := appearancePrecheck(expected); err != nil {
			return nil, err
		}
		if !slotOK(a.S("skin"), a.S("slot")) {
			return nil, fmt.Errorf("неизвестный слот")
		}
		if err := mutateSlotExpected(a.S("skin"), a.S("slot"), "", nil, expected); err != nil {
			return nil, err
		}
		snap, err := appearanceSnapshot()
		if err != nil {
			return nil, err
		}
		return M{"appearance": snap}, nil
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
type preparedArt struct {
	slot, name string
	data       []byte
}

func commitArtBatch(skin string, art []preparedArt) (int, error) {
	return commitArtBatchExpected(skin, art, "")
}

func commitArtBatchExpected(skin string, art []preparedArt, expected string) (int, error) {
	if len(art) == 0 {
		return 0, fmt.Errorf("арты не найдены")
	}
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
	if err := checkExpectedRevisionLocked(expected, false); err != nil {
		return 0, err
	}
	var changes []app.FileChange
	for _, a := range art {
		c, err := slotChanges(skin, a.slot, a.name, a.data)
		if err != nil {
			return 0, err
		}
		changes = append(changes, c...)
	}
	if err := commitAppearance(changes, "", "", nil); err != nil {
		return 0, err
	}
	return len(art), nil
}

func importSteamArt(d SkinDecl, expected ...string) (int, error) {
	token := ""
	if len(expected) > 0 {
		token = expected[0]
	}
	for _, root := range steamRoots() {
		cache := filepath.Join(root, "appcache", "librarycache")
		if !app.Exists(cache) {
			continue
		}
		var art []preparedArt
		for _, s := range d.Slots {
			found := false
			for _, name := range s.SteamCache {
				cands := []string{filepath.Join(cache, d.SteamAppID+"_"+name), filepath.Join(cache, d.SteamAppID, name)}
				if sub, _ := filepath.Glob(filepath.Join(cache, d.SteamAppID, "*", name)); len(sub) > 0 {
					cands = append(cands, sub...)
				}
				for _, c := range cands {
					b, err := regularFile(c)
					if os.IsNotExist(err) {
						continue
					}
					if err != nil {
						return 0, err
					}
					fn := s.ID + filepath.Ext(c)
					if err := validateSlotImage(fn, b); err != nil {
						return 0, err
					}
					art = append(art, preparedArt{slot: s.ID, name: fn, data: b})
					found = true
					break
				}
				if found {
					break
				}
			}
		}
		if len(art) > 0 {
			return commitArtBatchExpected(d.ID, art, token)
		}
	}
	return 0, fmt.Errorf("арты %s не найдены в кэше Steam — откройте игру в библиотеке Steam или загрузите картинки вручную", d.Name)
}
