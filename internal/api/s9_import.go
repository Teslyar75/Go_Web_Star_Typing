package api

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/authjwt"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

func init() {
	on("POST", "/api/import/preview", s9ImportPreview)
	on("POST", "/api/import/commit", s9ImportCommit)
	on("POST", "/api/import/from-desktop", s9ImportDesktop)
	on("POST", "/api/import/push", s9ImportPush)
	on("GET", "/api/import/export", s9ImportExport)
}

const (
	impMaxTotal = 200 << 20
	impMaxFiles = 6000
	impMaxFile  = 40 << 20
	impTTL      = 30 * time.Minute
)

var (
	impMu       sync.Mutex
	impPreviews = map[string]impHold{}
	impSkipDir  = map[string]bool{"backups": true, "cache": true, "logs": true, "idle_cache": true, "vocab_lazy_v1": true, "vocab_lazy": true}
	impSkins    = map[string]bool{"spaceship": true, "bathyscaphe": true, "steampunk": true, "scriptorium": true, "neon_city": true, "zen_garden": true}
)

type impHold struct {
	at   time.Time
	pkgs []impPkg
}

type impPkg struct {
	SourceID string
	Files    map[string][]byte
}

type impErr struct{ code, detail string }

func (e impErr) Error() string { return e.code }

func impGC() {
	now := time.Now()
	for k, v := range impPreviews {
		if now.Sub(v.at) > impTTL {
			delete(impPreviews, k)
		}
	}
}

func impSafe(rel string) (string, error) {
	rel = strings.ReplaceAll(rel, "\\", "/")
	rel = strings.TrimLeft(rel, "/")
	var parts []string
	for _, p := range strings.Split(rel, "/") {
		if p == "" || p == "." {
			continue
		}
		if p == ".." || strings.Contains(p, ":") {
			return "", impErr{"bad_path", rel}
		}
		parts = append(parts, p)
	}
	return strings.Join(parts, "/"), nil
}

func impSkipped(rel string) bool {
	parts := strings.Split(rel, "/")
	name := strings.ToLower(parts[len(parts)-1])
	for _, p := range parts[:max(0, len(parts)-1)] {
		if impSkipDir[p] {
			return true
		}
	}
	return strings.HasSuffix(name, ".tmp") || strings.HasSuffix(name, ".log") || strings.HasSuffix(name, ".migrated") ||
		strings.Contains(name, "token") || name == "github_access.json"
}

func impUnzip(raw []byte) (map[string][]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, impErr{"bad_zip", ""}
	}
	if len(zr.File) > impMaxFiles {
		return nil, impErr{"too_many_files", ""}
	}
	var total int64
	out := map[string][]byte{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		total += int64(f.UncompressedSize64)
		if total > impMaxTotal {
			return nil, impErr{"too_large", ""}
		}
		rel, err := impSafe(f.Name)
		if err != nil {
			return nil, err
		}
		if impSkipped(rel) || f.UncompressedSize64 > impMaxFile {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, impErr{"bad_zip", ""}
		}
		data, err := io.ReadAll(io.LimitReader(rc, impMaxFile+1))
		_ = rc.Close()
		if err != nil {
			return nil, impErr{"bad_zip", ""}
		}
		out[rel] = data
	}
	return out, nil
}

func (p impPkg) json(rel string) M {
	raw := p.Files[rel]
	if len(raw) == 0 {
		return M{}
	}
	var m M
	if json.Unmarshal(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}), &m) != nil {
		return M{}
	}
	return m
}

func (p impPkg) text(rel string) string {
	return string(bytes.TrimPrefix(p.Files[rel], []byte{0xEF, 0xBB, 0xBF}))
}

func (p impPkg) sha() string {
	h := sha256.New()
	keys := make([]string, 0, len(p.Files))
	for k := range p.Files {
		keys = append(keys, k)
	}
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	for _, rel := range keys {
		h.Write([]byte(rel))
		sum := sha256.Sum256(p.Files[rel])
		h.Write(sum[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (p impPkg) libraryIDs() []string {
	ids := map[string]bool{}
	for rel := range p.Files {
		parts := strings.Split(rel, "/")
		if len(parts) >= 4 && parts[0] == "library" && parts[1] == "texts" {
			ids[parts[2]] = true
		}
	}
	var out []string
	for id := range ids {
		out = append(out, id)
	}
	return out
}

func (p impPkg) summary() M {
	prof, en, st := p.json("profile.json"), p.json("english.json"), p.json("stats.json")
	sr, rd, settings := p.json("speedread.json"), p.json("radio.json"), p.json("settings.json")
	words, _ := en["words"].(map[string]any)
	known, mytr := 0, 0
	for _, v := range words {
		if m, ok := v.(map[string]any); ok {
			if truthy(m["known"]) {
				known++
			}
			if str(m["tr"]) != "" {
				mytr++
			}
		}
	}
	cards, _ := en["cards"].(map[string]any)
	lists, _ := en["lists"].([]any)
	wh, _ := en["warehouse"].(map[string]any)
	away, _ := wh["away"].([]any)
	cleared, _ := wh["cleared"].(map[string]any)
	attempts, _ := en["attempts"].([]any)
	runs, _ := st["runs"].([]any)
	keys, _ := st["keys"].(map[string]any)
	missions, _ := st["missions"].(map[string]any)
	sessions, _ := sr["sessions"].([]any)
	favs, _ := rd["favorites"].([]any)
	enXP := 0
	if xp, ok := en["xp"].(map[string]any); ok {
		enXP = integer(xp["total"])
	}
	skin := "spaceship"
	if impSkins[str(settings["skin"])] {
		skin = str(settings["skin"])
	}
	pin, _ := prof["pin"].(map[string]any)
	return M{
		"source_id": p.SourceID, "callsign": cut(orEmpty(prof["callsign"], p.SourceID), 32),
		"name": cut(str(prof["name"]), 64), "accent": orEmpty(prof["accent"], "cyan"), "avatar": "",
		"has_pin": pin != nil && str(pin["hash"]) != "", "skin": skin, "xp": integer(st["xp"]),
		"counts": M{
			"words_known": known, "my_translations": mytr, "cards": len(cards), "lists": len(lists),
			"warehouse_away": len(away), "warehouse_done": len(cleared), "speech_attempts": len(attempts),
			"english_xp": enXP, "runs": len(runs), "keys": len(keys), "missions": len(missions),
			"speed_sessions": len(sessions), "radio_favorites": len(favs), "library_texts": len(p.libraryIDs()),
			"cargo":   len(p.Files["cargo.txt"]) > 0 || str(p.json("session.json")["text"]) != "",
			"session": len(p.Files["session.json"]) > 0, "settings": len(settings) > 0,
		},
	}
}

func parseStpilot(files map[string][]byte) (impPkg, error) {
	raw := files["manifest.json"]
	var man M
	if json.Unmarshal(raw, &man) != nil {
		return impPkg{}, impErr{"bad_manifest", ""}
	}
	if str(man["format"]) != "stpilot" {
		return impPkg{}, impErr{"not_stpilot", ""}
	}
	pilot, _ := man["pilot"].(map[string]any)
	pkg := impPkg{SourceID: orEmpty(pilot["id"], "stpilot"), Files: map[string][]byte{}}
	listed, _ := man["files"].(map[string]any)
	for rel, h := range listed {
		safe, err := impSafe(rel)
		if err != nil {
			return impPkg{}, err
		}
		if impSkipped(safe) {
			continue
		}
		data := files["data/"+safe]
		if data == nil {
			return impPkg{}, impErr{"missing_file", safe}
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != str(h) {
			return impPkg{}, impErr{"corrupt_file", safe}
		}
		pkg.Files[safe] = data
	}
	prof := pkg.json("profile.json")
	for k, v := range pilot {
		prof[k] = v
	}
	pkg.Files["profile.json"], _ = json.Marshal(prof)
	return pkg, nil
}

func splitPackages(files map[string][]byte) ([]impPkg, error) {
	clean := map[string][]byte{}
	for k, v := range files {
		rel, err := impSafe(k)
		if err != nil {
			return nil, err
		}
		if !impSkipped(rel) {
			clean[rel] = v
		}
	}
	if len(clean) == 0 {
		return nil, impErr{"empty", ""}
	}
	if _, ok := clean["manifest.json"]; ok {
		pkg, err := parseStpilot(clean)
		if err != nil {
			return nil, err
		}
		return []impPkg{pkg}, nil
	}
	for k := range clean {
		if strings.HasSuffix(k, "/manifest.json") && strings.Count(k, "/") == 1 {
			root := strings.TrimSuffix(k, "manifest.json")
			sub := map[string][]byte{}
			for p, v := range clean {
				if strings.HasPrefix(p, root) {
					sub[strings.TrimPrefix(p, root)] = v
				}
			}
			pkg, err := parseStpilot(sub)
			if err != nil {
				return nil, err
			}
			return []impPkg{pkg}, nil
		}
	}
	var out []impPkg
	for k, v := range clean {
		if strings.HasSuffix(strings.ToLower(k), ".stpilot") {
			inner, err := impUnzip(v)
			if err != nil {
				return nil, err
			}
			pkg, err := parseStpilot(inner)
			if err != nil {
				return nil, err
			}
			out = append(out, pkg)
		}
	}
	dirs := map[string]bool{}
	for k := range clean {
		d, name := "", k
		if i := strings.LastIndex(k, "/"); i >= 0 {
			d, name = k[:i], k[i+1:]
		}
		if name == "profile.json" || name == "english.json" || name == "stats.json" {
			dirs[d] = true
		}
	}
	pilotDirs := map[string]bool{}
	for d := range dirs {
		parts := strings.Split(d, "/")
		if len(parts) >= 2 && parts[len(parts)-2] == "pilots" {
			pilotDirs[d] = true
		}
	}
	if len(pilotDirs) > 0 {
		dirs = pilotDirs
	}
	for d := range dirs {
		prefix := ""
		if d != "" {
			prefix = d + "/"
		}
		src := d
		if i := strings.LastIndex(d, "/"); i >= 0 {
			src = d[i+1:]
		}
		if src == "" {
			src = "pilot"
		}
		pkg := impPkg{SourceID: src, Files: map[string][]byte{}}
		for k, v := range clean {
			if strings.HasPrefix(k, prefix) {
				rel := strings.TrimPrefix(k, prefix)
				if d == "" && strings.HasPrefix(rel, "pilots/") {
					continue
				}
				pkg.Files[rel] = v
			}
		}
		out = append(out, pkg)
	}
	if len(out) == 0 {
		return nil, impErr{"no_pilots", ""}
	}
	return out, nil
}

func collectImportFiles(form *formPack) (map[string][]byte, error) {
	files := form.files["files"]
	if len(files) == 0 {
		files = form.files["file"]
	}
	if len(files) == 0 {
		return nil, herr(422, "file required")
	}
	if len(files) > impMaxFiles {
		return nil, herr(413, M{"code": "too_many_files"})
	}
	paths := form.fields["paths"]
	collected := map[string][]byte{}
	total := 0
	for i, f := range files {
		total += len(f.data)
		if total > impMaxTotal {
			return nil, impErr{"too_large", ""}
		}
		name := f.name
		if i < len(paths) && paths[i] != "" {
			name = paths[i]
		}
		if name == "" {
			name = "file" + itoa(i)
		}
		low := strings.ToLower(name)
		if len(files) == 1 && (strings.HasSuffix(low, ".zip") || strings.HasSuffix(low, ".stpilot")) {
			inner, err := impUnzip(f.data)
			if err != nil {
				return nil, err
			}
			for k, v := range inner {
				collected[k] = v
			}
		} else {
			rel, err := impSafe(name)
			if err != nil {
				return nil, err
			}
			collected[rel] = f.data
		}
	}
	return collected, nil
}

func impHTTP(err error) error {
	if e, ok := err.(impErr); ok {
		return herr(400, M{"code": e.code, "detail": e.detail})
	}
	return err
}

func s9ImportPreview(c *ctx) (any, error) {
	impMu.Lock()
	impGC()
	impMu.Unlock()
	form, err := readForm(c, impMaxTotal)
	if err != nil {
		return nil, err
	}
	collected, err := collectImportFiles(form)
	if err != nil {
		return nil, impHTTP(err)
	}
	pkgs, err := splitPackages(collected)
	if err != nil {
		return nil, impHTTP(err)
	}
	tokb := make([]byte, 18)
	_, _ = rand.Read(tokb)
	token := hex.EncodeToString(tokb)
	impMu.Lock()
	impPreviews[token] = impHold{at: time.Now(), pkgs: pkgs}
	impMu.Unlock()
	taken := map[string]int64{}
	rows, _ := c.rows(`SELECT id, callsign FROM pilots`)
	for _, r := range rows {
		taken[strings.ToLower(str(r["callsign"]))] = int64(integer(r["id"]))
	}
	done, _ := c.rows(`SELECT pilot_id, sha FROM pilot_import_log`)
	me := c.opt()
	out := []M{}
	for _, p := range pkgs {
		s := p.summary()
		s["callsign_taken"] = taken[strings.ToLower(str(s["callsign"]))] != 0
		var already []int64
		for _, r := range done {
			if str(r["sha"]) == p.sha() {
				already = append(already, int64(integer(r["pilot_id"])))
			}
		}
		if already == nil {
			already = []int64{}
		}
		s["already_imported_into"] = already
		s["can_merge"] = me != nil && !me.IsGuest
		s["callsign_mismatch"] = me != nil && !strings.EqualFold(str(s["callsign"]), me.Callsign)
		out = append(out, s)
	}
	meName := any(nil)
	if me != nil {
		meName = me.Callsign
	}
	return M{"token": token, "pilots": out, "me": meName}, nil
}

func freeCallsign(c *ctx, base string) string {
	base = cut(strings.TrimSpace(base), 16)
	if base == "" {
		base = "Pilot"
	}
	taken, _ := c.a.DB.CallsignTaken(c, base)
	if !taken {
		return base
	}
	for i := 2; i < 100; i++ {
		cand := cut(base, 13) + "-" + itoa(i)
		ok, _ := c.a.DB.CallsignTaken(c, cand)
		if !ok {
			return cand
		}
	}
	return "P-" + makeCode(6)
}

func applyPackage(c *ctx, pkg impPkg, pilot *store.Pilot, merge bool) (M, error) {
	rep := M{"cards": 0, "words_known": 0, "my_translations": 0, "lists": 0, "list_items": 0, "warehouse_shelf": 0,
		"warehouse_away": 0, "warehouse_done": 0, "speech_attempts": 0, "english_xp": 0, "runs": 0, "keys": 0,
		"missions": 0, "speed_sessions": 0, "schulte_runs": 0, "lounge_best": 0, "radio_favorites": 0,
		"library_texts": 0, "words_added_to_vocab": 0, "skipped": []string{}}
	prof, st, settings := pkg.json("profile.json"), pkg.json("stats.json"), pkg.json("settings.json")
	if !merge {
		pilot.DisplayName = cut(orEmpty(prof["name"], orEmpty(pilot.DisplayName, pilot.Callsign)), 64)
		if str(prof["accent"]) != "" {
			pilot.Accent = cut(str(prof["accent"]), 32)
		}
		if pin, ok := prof["pin"].(map[string]any); ok && str(pin["hash"]) != "" && str(pin["salt"]) != "" {
			pilot.PINHash = authjwt.DesktopHash(integer(pin["iter"]), str(pin["salt"]), str(pin["hash"]))
		}
		if impSkins[str(settings["skin"])] {
			pilot.Skin = str(settings["skin"])
		}
		pilot.XP = integer(st["xp"])
	} else if integer(st["xp"]) > pilot.XP {
		pilot.XP = integer(st["xp"])
	}
	if err := c.a.DB.UpdatePilot(c, pilot); err != nil {
		return nil, err
	}
	sum := pkg.summary()
	counts, _ := sum["counts"].(M)
	for _, k := range []string{"words_known", "cards", "lists", "runs", "radio_favorites"} {
		rep[k] = counts[k]
	}
	client := M{}
	if cargo := pkg.text("cargo.txt"); cargo != "" {
		client["cargo"] = M{"text": cargo, "original": orEmpty(pkg.text("cargo_original.txt"), cargo), "index": 0, "typed": 0, "errors": 0, "elapsed": 0}
	}
	if lang := str(settings["lang"]); lang == "ru" || lang == "uk" || lang == "en" || lang == "de" {
		client["lang"] = lang
	}
	return M{"report": rep, "client": client}, nil
}

func importLibrary(c *ctx, pkg impPkg, pilot *store.Pilot, report M) {
	n := 0
	for _, id := range pkg.libraryIDs() {
		orig := pkg.text("library/texts/" + id + "/original.txt")
		if orig == "" {
			orig = pkg.text("library/texts/" + id + "/text.txt")
		}
		if orig == "" {
			continue
		}
		meta := pkg.json("library/texts/" + id + "/meta.json")
		title := orEmpty(meta["title"], "Imported "+id)
		lang := orEmpty(meta["lang"], "en")
		tr := pkg.text("library/texts/" + id + "/translation.txt")
		var err error
		if tr != "" {
			_, err = c.a.DB.ImportBilingual(c, title, lang, orEmpty(meta["lang_tgt"], "ru"), "import", orig, tr, pilot.ID)
		} else {
			_, err = c.a.DB.ImportMono(c, title, lang, "import", orig, pilot.ID)
		}
		if err == nil {
			n++
		}
	}
	report["library_texts"] = n
}

func mergeInto(c *ctx, pkg impPkg, me *store.Pilot) (M, error) {
	res, err := applyPackage(c, pkg, me, true)
	if err != nil {
		return nil, err
	}
	me, _ = c.a.DB.PilotByID(c, me.ID)
	rep, _ := res["report"].(M)
	importLibrary(c, pkg, me, rep)
	_, _ = c.insert(`INSERT OR IGNORE INTO pilot_import_log(pilot_id, sha, source_id, created_at) VALUES(?,?,?,?)`, me.ID, pkg.sha(), cut(pkg.SourceID, 64), nowStamp())
	return M{"pilot": M{"id": me.ID, "callsign": me.Callsign, "xp": me.XP, "skin": me.Skin, "has_pin": me.PINHash != ""}, "report": res["report"], "client": res["client"]}, nil
}

func s9ImportCommit(c *ctx) (any, error) {
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	impMu.Lock()
	impGC()
	hold, ok := impPreviews[str(b["token"])]
	impMu.Unlock()
	if !ok {
		return nil, herr(410, M{"code": "preview_expired"})
	}
	var pkg *impPkg
	for i := range hold.pkgs {
		if hold.pkgs[i].SourceID == str(b["source_id"]) {
			pkg = &hold.pkgs[i]
		}
	}
	if pkg == nil {
		return nil, herr(404, M{"code": "pilot_not_in_package"})
	}
	mode := orEmpty(b["mode"], "new")
	me := c.opt()
	var pilot *store.Pilot
	if mode == "merge" {
		if me == nil || me.IsGuest {
			return nil, herr(401, M{"code": "login_to_merge"})
		}
		if !strings.EqualFold(str(pkg.summary()["callsign"]), me.Callsign) && !truthy(b["confirm_identity"]) {
			return nil, herr(400, M{"code": "callsign_mismatch"})
		}
		if !truthy(b["force"]) {
			row, _ := c.row(`SELECT id FROM pilot_import_log WHERE pilot_id=? AND sha=?`, me.ID, pkg.sha())
			if row != nil {
				return nil, herr(409, M{"code": "already_imported"})
			}
		}
		return mergeInto(c, *pkg, me)
	}
	cs := strings.TrimSpace(str(b["callsign"]))
	if cs == "" {
		cs = freeCallsign(c, str(pkg.summary()["callsign"]))
	}
	if e := validateCallsign(cs); e != "" {
		return nil, herr(400, M{"code": e})
	}
	taken, _ := c.a.DB.CallsignTaken(c, cs)
	if taken {
		return nil, herr(400, M{"code": "callsign taken"})
	}
	pilot = &store.Pilot{Callsign: cs, DisplayName: cs, Skin: "spaceship", Accent: "cyan", InterfaceLanguage: "uk"}
	if err := c.a.DB.CreatePilot(c, pilot); err != nil {
		return nil, err
	}
	res, err := applyPackage(c, *pkg, pilot, false)
	if err != nil {
		return nil, err
	}
	pilot, _ = c.a.DB.PilotByID(c, pilot.ID)
	rep, _ := res["report"].(M)
	importLibrary(c, *pkg, pilot, rep)
	_, _ = c.insert(`INSERT OR IGNORE INTO pilot_import_log(pilot_id, sha, source_id, created_at) VALUES(?,?,?,?)`, pilot.ID, pkg.sha(), cut(pkg.SourceID, 64), nowStamp())
	if tok, err := authjwt.MakeToken(c.a.Secret, pilot.ID, pilot.AuthEpoch, "", time.Now()); err == nil {
		setCookie(c.w, tok, c.r.TLS != nil || c.a.Public)
	}
	if len(hold.pkgs) <= 1 {
		impMu.Lock()
		delete(impPreviews, str(b["token"]))
		impMu.Unlock()
	}
	return M{"pilot": M{"id": pilot.ID, "callsign": pilot.Callsign, "xp": pilot.XP, "skin": pilot.Skin, "has_pin": pilot.PINHash != ""}, "report": res["report"], "client": res["client"]}, nil
}

func loadDesktopPkg(c *ctx, callsign string) (impPkg, error) {
	if c.a.Desktop == "" {
		return impPkg{}, herr(503, M{"code": "desktop_unavailable"})
	}
	dir, err := findDesktopDir(c.a.Desktop, callsign)
	if err != nil {
		return impPkg{}, herr(404, M{"code": "desktop_pilot_not_found"})
	}
	files := map[string][]byte{}
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return nil
		}
		safe, err := impSafe(rel)
		if err != nil || impSkipped(safe) {
			return nil
		}
		if info.Size() > impMaxFile {
			return nil
		}
		data, err := os.ReadFile(path)
		if err == nil {
			files[safe] = data
		}
		return nil
	})
	return impPkg{SourceID: callsign, Files: files}, nil
}

func s9ImportDesktop(c *ctx) (any, error) {
	me, err := c.me()
	if err != nil {
		return nil, err
	}
	if me.IsGuest {
		return nil, herr(401, M{"code": "login_required"})
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	pkg, err := loadDesktopPkg(c, str(b["callsign"]))
	if err != nil {
		return nil, err
	}
	hash, _ := readDesktopPIN(c.a.Desktop, str(b["callsign"]))
	if hash != "" && !authjwt.VerifyPIN(str(b["pin"]), hash) {
		return nil, herr(401, M{"code": "bad_pin"})
	}
	if !truthy(b["confirm_identity"]) && !strings.EqualFold(str(pkg.summary()["callsign"]), me.Callsign) {
		return nil, herr(400, M{"code": "callsign_mismatch"})
	}
	return mergeInto(c, pkg, me)
}

func s9ImportPush(c *ctx) (any, error) {
	me, err := c.me()
	if err != nil {
		return nil, err
	}
	if me.IsGuest {
		return nil, herr(401, M{"code": "login_required"})
	}
	form, err := readForm(c, impMaxTotal)
	if err != nil {
		return nil, err
	}
	collected, err := collectImportFiles(form)
	if err != nil {
		return nil, impHTTP(err)
	}
	pkgs, err := splitPackages(collected)
	if err != nil {
		return nil, impHTTP(err)
	}
	if len(pkgs) != 1 {
		return nil, herr(400, M{"code": "multiple_pilots"})
	}
	confirm := truthy(form.field("confirm_identity"))
	if q := strings.ToLower(c.q("confirm_identity")); q == "1" || q == "true" || q == "yes" || q == "on" {
		confirm = true
	}
	if !confirm && !strings.EqualFold(str(pkgs[0].summary()["callsign"]), me.Callsign) {
		return nil, herr(400, M{"code": "callsign_mismatch"})
	}
	return mergeInto(c, pkgs[0], me)
}

func s9ImportExport(c *ctx) (any, error) {
	me, err := c.me()
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	prof := M{"id": "web-" + itoa64(me.ID), "callsign": me.Callsign, "name": me.DisplayName, "accent": me.Accent, "avatar": M{"kind": "builtin", "glyph": "star"}}
	files["profile.json"], _ = json.Marshal(prof)
	st := M{"xp": me.XP, "runs": []any{}, "keys": M{}, "missions": M{}}
	files["stats.json"], _ = json.Marshal(st)
	files["settings.json"], _ = json.Marshal(M{"skin": me.Skin})
	manFiles := M{}
	for rel, data := range files {
		sum := sha256.Sum256(data)
		manFiles[rel] = hex.EncodeToString(sum[:])
	}
	man, _ := json.Marshal(M{"format": "stpilot", "pilot": M{"id": "web-" + itoa64(me.ID), "callsign": me.Callsign, "name": me.DisplayName}, "files": manFiles})
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("manifest.json")
	_, _ = w.Write(man)
	for rel, data := range files {
		w, _ := zw.Create("data/" + rel)
		_, _ = w.Write(data)
	}
	_ = zw.Close()
	safe := ""
	for _, r := range me.Callsign {
		if r < 128 && (r == '-' || r == '_' || (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')) {
			safe += string(r)
		}
	}
	if safe == "" {
		safe = "pilot"
	}
	writeBytes(c, 200, "application/zip", buf.Bytes(), map[string]string{"Content-Disposition": `attachment; filename="` + safe + `.stpilot"`})
	return handled, nil
}
