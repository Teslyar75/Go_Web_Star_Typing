package api

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/authjwt"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

var (
	callsignRE = regexp.MustCompile(`^[0-9A-Za-zА-Яа-яЁёІіЇїЄєҐґ][0-9A-Za-zА-Яа-яЁёІіЇїЄєҐґ \-]{1,15}$`)
	accents    = []string{"cyan", "amber", "green", "purple", "red", "magenta"}
	skins      = map[string]bool{
		"spaceship": true, "bathyscaphe": true, "steampunk": true, "scriptorium": true,
		"neon_city": true, "zen_garden": true, "old_england": true,
	}
	pinChars = map[rune]bool{}
)

func init() {
	for _, r := range "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ" +
		"абвгдеёжзийклмнопрстуфхцчшщъыьэюяАБВГДЕЁЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯіїєґІЇЄҐ" {
		pinChars[r] = true
	}
}

type pilotOut struct {
	ID                int64  `json:"id"`
	Callsign          string `json:"callsign"`
	DisplayName       string `json:"display_name"`
	Skin              string `json:"skin"`
	XP                int    `json:"xp"`
	Accent            string `json:"accent"`
	AvatarData        string `json:"avatar_data"`
	IsGuest           bool   `json:"is_guest"`
	IsDeveloper       bool   `json:"is_developer"`
	IsTeacher         bool   `json:"is_teacher"`
	LearningLanguage  string `json:"learning_language"`
	InterfaceLanguage string `json:"interface_language"`
	City              string `json:"city"`
	Token             string `json:"token,omitempty"`
}

func outPilot(p *store.Pilot, token string) pilotOut {
	return pilotOut{
		ID: p.ID, Callsign: p.Callsign, DisplayName: p.DisplayName, Skin: p.Skin, XP: p.XP,
		Accent: p.Accent, AvatarData: p.AvatarData, IsGuest: p.IsGuest, IsTeacher: p.IsTeacher,
		LearningLanguage: p.LearningLanguage, InterfaceLanguage: p.InterfaceLanguage, City: p.City,
		Token: token,
	}
}

func (a *API) servePilots(w http.ResponseWriter, r *http.Request, p string) {
	rest := strings.TrimPrefix(p, "/api/pilots")
	rest = strings.TrimPrefix(rest, "/")
	switch {
	case r.Method == http.MethodPost && rest == "register":
		a.register(w, r)
	case r.Method == http.MethodPost && rest == "login":
		a.login(w, r)
	case r.Method == http.MethodPost && rest == "login-desktop":
		a.loginDesktop(w, r)
	case r.Method == http.MethodPost && rest == "guest":
		a.guest(w, r)
	case r.Method == http.MethodPost && rest == "logout":
		a.logout(w, r)
	case r.Method == http.MethodGet && rest == "me":
		a.me(w, r)
	case r.Method == http.MethodPatch && rest == "me":
		a.patchMe(w, r)
	case r.Method == http.MethodPost && rest == "me/pin":
		a.changePIN(w, r)
	case r.Method == http.MethodGet && rest == "me/export":
		a.exportMe(w, r)
	case r.Method == http.MethodGet && rest == "roster":
		a.roster(w, r)
	case r.Method == http.MethodGet && rest == "honor":
		a.honor(w, r)
	case r.Method == http.MethodGet && rest == "dossier":
		a.dossier(w, r)
	case r.Method == http.MethodDelete && rest != "":
		id, err := strconv.ParseInt(rest, 10, 64)
		if err != nil || strings.Contains(rest, "/") {
			fail(w, http.StatusNotFound, "not found")
			return
		}
		a.deletePilot(w, r, id)
	case r.Method == http.MethodPost && strings.HasSuffix(rest, "/clear-pin"):
		fail(w, http.StatusGone, "use /api/pilots/me/pin")
	default:
		fail(w, http.StatusNotFound, "not found")
	}
}

func validateCallsign(cs string) string {
	cs = strings.TrimSpace(cs)
	if utf8.RuneCountInString(cs) < 2 {
		return "callsign_short"
	}
	if utf8.RuneCountInString(cs) > 16 {
		return "callsign_long"
	}
	if !callsignRE.MatchString(cs) {
		return "callsign_chars"
	}
	return ""
}

func validatePIN(pin string) string {
	n := utf8.RuneCountInString(pin)
	if n < 4 || n > 32 {
		return "pin_length"
	}
	for _, r := range pin {
		if !pinChars[r] {
			return "pin_chars"
		}
	}
	return ""
}

func (a *API) pinLocked(key string) float64 {
	a.pinMu.Lock()
	defer a.pinMu.Unlock()
	st := a.pinFail[strings.ToLower(strings.TrimSpace(key))]
	return max(0, st.until.Sub(time.Now()).Seconds())
}

func (a *API) pinFailInc(key string) (int, float64) {
	a.pinMu.Lock()
	defer a.pinMu.Unlock()
	k := strings.ToLower(strings.TrimSpace(key))
	st := a.pinFail[k]
	st.n++
	wait := 0.0
	if st.n >= 3 {
		wait = min(300, 30*float64(int(1)<<min(uint(st.n-3), 4)))
	}
	st.until = time.Now().Add(time.Duration(wait * float64(time.Second)))
	a.pinFail[k] = st
	return st.n, wait
}

func (a *API) pinOK(key string) {
	a.pinMu.Lock()
	delete(a.pinFail, strings.ToLower(strings.TrimSpace(key)))
	a.pinMu.Unlock()
}

func (a *API) issue(w http.ResponseWriter, r *http.Request, p *store.Pilot) {
	tok, err := authjwt.MakeToken(a.Secret, p.ID, p.AuthEpoch, "", time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, "token error")
		return
	}
	setCookie(w, tok, r.TLS != nil || a.Public)
	writeJSON(w, http.StatusOK, outPilot(p, tok))
}

func (a *API) register(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Callsign    string `json:"callsign"`
		PIN         string `json:"pin"`
		DisplayName string `json:"display_name"`
		Skin        string `json:"skin"`
		Accent      string `json:"accent"`
		Avatar      string `json:"avatar"`
		City        string `json:"city"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, http.StatusBadRequest, "bad json")
		return
	}
	cs := strings.TrimSpace(body.Callsign)
	if a.Public && len(body.PIN) < 8 {
		fail(w, http.StatusBadRequest, "pin_weak")
		return
	}
	if err := validateCallsign(cs); err != "" {
		fail(w, http.StatusBadRequest, err)
		return
	}
	taken, err := a.DB.CallsignTaken(r.Context(), cs)
	if err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	if taken {
		fail(w, http.StatusBadRequest, "callsign taken")
		return
	}
	if body.PIN != "" {
		if err := validatePIN(body.PIN); err != "" {
			fail(w, http.StatusBadRequest, err)
			return
		}
	}
	n, _ := a.DB.CountPilots(r.Context())
	accent := accents[n%len(accents)]
	for _, x := range accents {
		if body.Accent == x {
			accent = x
			break
		}
	}
	skin := "spaceship"
	if skins[body.Skin] {
		skin = body.Skin
	}
	hash := ""
	if body.PIN != "" {
		hash, err = authjwt.HashPIN(body.PIN)
		if err != nil {
			fail(w, http.StatusInternalServerError, "hash")
			return
		}
	}
	dn := strings.TrimSpace(body.DisplayName)
	if dn == "" {
		dn = cs
	}
	p := &store.Pilot{
		Callsign: cs, DisplayName: dn, PINHash: hash, Skin: skin, Accent: accent,
		City: strings.TrimSpace(body.City), InterfaceLanguage: "uk",
	}
	if err := a.DB.CreatePilot(r.Context(), p); err != nil {
		if errors.Is(err, store.ErrConflict) {
			fail(w, http.StatusBadRequest, "callsign taken")
			return
		}
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	a.issue(w, r, p)
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Callsign string `json:"callsign"`
		PIN      string `json:"pin"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, http.StatusBadRequest, "bad json")
		return
	}
	if wait := a.pinLocked(body.Callsign); wait > 0 {
		fail(w, http.StatusTooManyRequests, map[string]any{"code": "pin_locked", "retry_after": int(wait) + 1})
		return
	}
	p, err := a.DB.PilotByCallsign(r.Context(), body.Callsign)
	ok := err == nil && authjwt.VerifyPIN(body.PIN, p.PINHash) && !(a.Public && p.PINHash == "")
	if !ok {
		n, wait := a.pinFailInc(body.Callsign)
		fail(w, http.StatusUnauthorized, map[string]any{"code": "bad_pin", "fails": n, "retry_after": int(wait)})
		return
	}
	a.pinOK(body.Callsign)
	if body.PIN != "" && strings.HasPrefix(p.PINHash, authjwt.DesktopPrefix) && authjwt.VerifyPIN(body.PIN, p.PINHash) {
		if h, err := authjwt.HashPIN(body.PIN); err == nil {
			p.PINHash = h
			_ = a.DB.UpdatePilot(r.Context(), p)
		}
	}
	a.issue(w, r, p)
}

func (a *API) guest(w http.ResponseWriter, r *http.Request) {
	var raw [3]byte
	_, _ = rand.Read(raw[:])
	cs := "Guest-" + hex.EncodeToString(raw[:])
	p := &store.Pilot{Callsign: cs, DisplayName: cs, Skin: "spaceship", Accent: "cyan", IsGuest: true, InterfaceLanguage: "uk"}
	if err := a.DB.CreatePilot(r.Context(), p); err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	tok, err := authjwt.MakeToken(a.Secret, p.ID, p.AuthEpoch, "", time.Now())
	if err != nil {
		fail(w, http.StatusInternalServerError, "token")
		return
	}
	setCookie(w, tok, r.TLS != nil || a.Public)
	writeJSON(w, http.StatusOK, outPilot(p, ""))
}

func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	clearCookie(w)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *API) me(w http.ResponseWriter, r *http.Request) {
	p, _ := a.optionalPilot(r)
	if p == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("null\n"))
		return
	}
	writeJSON(w, http.StatusOK, outPilot(p, ""))
}

func (a *API) patchMe(w http.ResponseWriter, r *http.Request) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	var body struct {
		DisplayName       *string `json:"display_name"`
		Skin              *string `json:"skin"`
		Accent            *string `json:"accent"`
		LearningLanguage  *string `json:"learning_language"`
		InterfaceLanguage *string `json:"interface_language"`
		City              *string `json:"city"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, http.StatusBadRequest, "bad json")
		return
	}
	if body.Skin != nil {
		if !skins[*body.Skin] {
			fail(w, http.StatusBadRequest, "unknown skin")
			return
		}
		p.Skin = *body.Skin
	}
	if body.Accent != nil {
		ok := false
		for _, x := range accents {
			if x == *body.Accent {
				ok = true
				break
			}
		}
		if !ok {
			fail(w, http.StatusBadRequest, "unknown accent")
			return
		}
		p.Accent = *body.Accent
	}
	if body.DisplayName != nil && strings.TrimSpace(*body.DisplayName) != "" {
		p.DisplayName = strings.TrimSpace(*body.DisplayName)
	}
	if body.LearningLanguage != nil {
		p.LearningLanguage = strings.ToLower(strings.TrimSpace(*body.LearningLanguage))
	}
	if body.InterfaceLanguage != nil {
		p.InterfaceLanguage = strings.ToLower(strings.TrimSpace(*body.InterfaceLanguage))
	}
	if body.City != nil {
		p.City = strings.TrimSpace(*body.City)
	}
	if err := a.DB.UpdatePilot(r.Context(), p); err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	writeJSON(w, http.StatusOK, outPilot(p, ""))
}

func (a *API) changePIN(w http.ResponseWriter, r *http.Request) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	var body struct {
		OldPIN string `json:"old_pin"`
		NewPIN string `json:"new_pin"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, http.StatusBadRequest, "bad json")
		return
	}
	if wait := a.pinLocked(p.Callsign); wait > 0 {
		fail(w, http.StatusTooManyRequests, map[string]any{"code": "pin_locked", "retry_after": int(wait) + 1})
		return
	}
	if !authjwt.VerifyPIN(body.OldPIN, p.PINHash) {
		n, wait := a.pinFailInc(p.Callsign)
		fail(w, http.StatusForbidden, map[string]any{"code": "bad_pin", "fails": n, "retry_after": int(wait)})
		return
	}
	a.pinOK(p.Callsign)
	if a.Public && len(body.NewPIN) < 8 && body.NewPIN != "" {
		fail(w, http.StatusBadRequest, "pin_weak")
		return
	}
	if body.NewPIN != "" {
		if err := validatePIN(body.NewPIN); err != "" {
			fail(w, http.StatusBadRequest, err)
			return
		}
		h, err := authjwt.HashPIN(body.NewPIN)
		if err != nil {
			fail(w, http.StatusInternalServerError, "hash")
			return
		}
		p.PINHash = h
	} else {
		p.PINHash = ""
	}
	p.AuthEpoch++
	if err := a.DB.UpdatePilot(r.Context(), p); err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "has_pin": p.PINHash != ""})
}

func (a *API) roster(w http.ResponseWriter, r *http.Request) {
	me, _ := a.optionalPilot(r)
	var list []store.Pilot
	if a.Public {
		if me == nil {
			writeJSON(w, http.StatusOK, []any{})
			return
		}
		list = []store.Pilot{*me}
	} else {
		var err error
		list, err = a.DB.ListPilots(r.Context(), 40)
		if err != nil {
			fail(w, http.StatusInternalServerError, "db")
			return
		}
	}
	out := make([]map[string]any, 0, len(list))
	for i := range list {
		p := &list[i]
		rank, lo, hi := store.RankFor(p.XP)
		sess, _ := a.DB.AllSessions(r.Context(), p.ID)
		best := 0.0
		var last any
		for _, s := range sess {
			if s.CPM > best {
				best = s.CPM
			}
		}
		card := map[string]any{
			"id": p.ID, "callsign": p.Callsign, "display_name": or(p.DisplayName, p.Callsign),
			"accent": p.Accent, "skin": p.Skin, "xp": p.XP, "xp_lo": lo, "xp_hi": hi, "rank": rank,
			"avatar_data": p.AvatarData, "is_guest": p.IsGuest, "has_pin": p.PINHash != "",
			"best_cpm": best, "sessions": len(sess), "last_at": last,
		}
		out = append(out, card)
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) honor(w http.ResponseWriter, r *http.Request) {
	me, _ := a.optionalPilot(r)
	if a.Public && me == nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	list, err := a.DB.ListPilots(r.Context(), 50)
	if err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	out := make([]map[string]any, 0, len(list))
	for i := range list {
		p := &list[i]
		if a.Public && !p.InRating && (me == nil || me.ID != p.ID) {
			continue
		}
		sess, _ := a.DB.AllSessions(r.Context(), p.ID)
		best := 0.0
		for _, s := range sess {
			if s.CPM > best {
				best = s.CPM
			}
		}
		out = append(out, map[string]any{"callsign": p.Callsign, "xp": p.XP, "best_cpm": best, "sessions": len(sess)})
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) dossier(w http.ResponseWriter, r *http.Request) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	sess, _ := a.DB.AllSessions(r.Context(), p.ID)
	shelf, _ := a.DB.ListShelf(r.Context(), p.ID)
	var cpm []float64
	for _, s := range sess {
		if s.CPM > 0 {
			cpm = append(cpm, s.CPM)
		}
	}
	best, avg := 0.0, 0.0
	if len(cpm) > 0 {
		sum := 0.0
		for _, v := range cpm {
			if v > best {
				best = v
			}
			sum += v
		}
		avg = sum / float64(len(cpm))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"days": 7, "sessions": len(sess), "best_cpm": best, "avg_cpm": avg,
		"books_on_shelf": len(shelf), "english_reviews": 0, "english_cards": 0, "speed_runs": 0,
		"xp": p.XP, "is_guest": p.IsGuest,
	})
}

func (a *API) exportMe(w http.ResponseWriter, r *http.Request) {
	p := a.requirePilot(w, r)
	if p == nil {
		return
	}
	sess, _ := a.DB.ListSessions(r.Context(), p.ID, 200)
	rows := make([]map[string]any, 0, len(sess))
	for _, s := range sess {
		rows = append(rows, map[string]any{
			"mode": s.Mode, "lang": s.Lang, "chars": s.Chars, "typed": s.Typed, "errors": s.Errors,
			"elapsed": s.Elapsed, "cpm": s.CPM, "acc": s.Acc, "rhythm": s.Rhythm, "best_streak": s.BestStreak,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"format": "stpilot", "version": 1, "callsign": p.Callsign, "display_name": p.DisplayName,
		"name": p.DisplayName, "xp": p.XP, "skin": p.Skin, "accent": p.Accent, "avatar_data": p.AvatarData,
		"sessions": rows,
	})
}

func (a *API) deletePilot(w http.ResponseWriter, r *http.Request, id int64) {
	me, _ := a.optionalPilot(r)
	p, err := a.DB.PilotByID(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		fail(w, http.StatusNotFound, "pilot not found")
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	if me == nil || me.ID != p.ID {
		fail(w, http.StatusForbidden, "login as this pilot or use admin token")
		return
	}
	if err := a.DB.DeletePilot(r.Context(), id); err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	clearCookie(w)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *API) loginDesktop(w http.ResponseWriter, r *http.Request) {
	if a.Public {
		fail(w, http.StatusServiceUnavailable, map[string]string{"code": "desktop_data_unavailable"})
		return
	}
	var body struct {
		Callsign string `json:"callsign"`
		PIN      string `json:"pin"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, http.StatusBadRequest, "bad json")
		return
	}
	key := "desktop:" + body.Callsign
	if wait := a.pinLocked(key); wait > 0 {
		fail(w, http.StatusTooManyRequests, map[string]any{"code": "pin_locked", "retry_after": int(wait) + 1})
		return
	}
	if a.Desktop == "" {
		fail(w, http.StatusServiceUnavailable, map[string]string{"code": "desktop_data_unavailable"})
		return
	}
	hash, err := readDesktopPIN(a.Desktop, body.Callsign)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			fail(w, http.StatusNotFound, map[string]string{"code": "not_found"})
			return
		}
		fail(w, http.StatusServiceUnavailable, map[string]string{"code": "desktop_data_unavailable"})
		return
	}
	if !authjwt.VerifyPIN(body.PIN, hash) {
		n, wait := a.pinFailInc(key)
		fail(w, http.StatusUnauthorized, map[string]any{"code": "bad_pin", "fails": n, "retry_after": int(wait)})
		return
	}
	a.pinOK(key)
	cs := strings.TrimSpace(body.Callsign)
	p, err := a.DB.PilotByCallsign(r.Context(), cs)
	if errors.Is(err, store.ErrNotFound) {
		if e := validateCallsign(cs); e != "" {
			fail(w, http.StatusBadRequest, e)
			return
		}
		n, _ := a.DB.CountPilots(r.Context())
		whash := hash
		if body.PIN != "" {
			if h, e := authjwt.HashPIN(body.PIN); e == nil {
				whash = h
			}
		}
		p = &store.Pilot{Callsign: cs, DisplayName: cs, PINHash: whash, Skin: "spaceship",
			Accent: accents[n%len(accents)], InterfaceLanguage: "uk"}
		if err := a.DB.CreatePilot(r.Context(), p); err != nil {
			fail(w, http.StatusInternalServerError, "db")
			return
		}
	} else if err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	a.issue(w, r, p)
}

func (a *API) desktopTicket(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Callsign string `json:"callsign"`
		Ticket   string `json:"ticket"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, http.StatusBadRequest, "bad json")
		return
	}
	if a.Public || a.Desktop == "" {
		fail(w, http.StatusServiceUnavailable, map[string]string{"code": "desktop_data_unavailable"})
		return
	}
	dir, err := findDesktopDir(a.Desktop, body.Callsign)
	if err != nil {
		fail(w, http.StatusNotFound, map[string]string{"code": "not_found"})
		return
	}
	if !ticketValid(dir, body.Ticket) {
		fail(w, http.StatusUnauthorized, map[string]string{"code": "bad_ticket"})
		return
	}
	cs := strings.TrimSpace(body.Callsign)
	p, err := a.DB.PilotByCallsign(r.Context(), cs)
	if errors.Is(err, store.ErrNotFound) {
		if e := validateCallsign(cs); e != "" {
			fail(w, http.StatusBadRequest, e)
			return
		}
		n, _ := a.DB.CountPilots(r.Context())
		hash, _ := readDesktopPIN(a.Desktop, cs)
		p = &store.Pilot{Callsign: cs, DisplayName: cs, PINHash: hash, Skin: "spaceship",
			Accent: accents[n%len(accents)], InterfaceLanguage: "uk"}
		if err := a.DB.CreatePilot(r.Context(), p); err != nil {
			fail(w, http.StatusInternalServerError, "db")
			return
		}
	} else if err != nil {
		fail(w, http.StatusInternalServerError, "db")
		return
	}
	a.issue(w, r, p)
}

func readDesktopPIN(root, callsign string) (string, error) {
	dir, err := findDesktopDir(root, callsign)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(dir, "profile.json"))
	if err != nil {
		return "", store.ErrNotFound
	}
	var doc struct {
		PIN struct {
			Iter int    `json:"iter"`
			Salt string `json:"salt"`
			Hash string `json:"hash"`
		} `json:"pin"`
	}
	if err := json.Unmarshal(b, &doc); err != nil || doc.PIN.Hash == "" || doc.PIN.Salt == "" {
		return "", nil
	}
	return authjwt.DesktopHash(doc.PIN.Iter, doc.PIN.Salt, doc.PIN.Hash), nil
}

func findDesktopDir(root, callsign string) (string, error) {
	want := strings.ToLower(strings.TrimSpace(callsign))
	if want == "" {
		return "", store.ErrNotFound
	}
	regPath := filepath.Join(root, "pilots.json")
	if b, err := os.ReadFile(regPath); err == nil {
		var doc struct {
			Pilots []map[string]any `json:"pilots"`
		}
		if json.Unmarshal(b, &doc) == nil {
			var hits []string
			for _, e := range doc.Pilots {
				cs, _ := e["callsign"].(string)
				if strings.ToLower(strings.TrimSpace(cs)) != want {
					continue
				}
				id := ""
				switch v := e["dir"].(type) {
				case string:
					id = v
				}
				if id == "" {
					switch v := e["id"].(type) {
					case string:
						id = v
					case float64:
						id = strconv.FormatInt(int64(v), 10)
					}
				}
				d := filepath.Join(root, "pilots", id)
				if st, err := os.Stat(d); err == nil && st.IsDir() {
					hits = append(hits, d)
				}
			}
			if len(hits) == 1 {
				return hits[0], nil
			}
			if len(hits) > 1 {
				return "", errors.New("ambiguous")
			}
		}
	}
	pilotsDir := filepath.Join(root, "pilots")
	entries, err := os.ReadDir(pilotsDir)
	if err != nil {
		return "", store.ErrNotFound
	}
	var hits []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(pilotsDir, e.Name(), "profile.json"))
		if err != nil {
			continue
		}
		var prof struct {
			Callsign string `json:"callsign"`
		}
		if json.Unmarshal(b, &prof) == nil && strings.ToLower(strings.TrimSpace(prof.Callsign)) == want {
			hits = append(hits, filepath.Join(pilotsDir, e.Name()))
		}
	}
	if len(hits) == 1 {
		return hits[0], nil
	}
	if len(hits) == 0 {
		return "", store.ErrNotFound
	}
	return "", errors.New("ambiguous")
}

func ticketValid(pilotDir, ticket string) bool {
	b, err := os.ReadFile(filepath.Join(pilotDir, "web_ticket.json"))
	if err != nil {
		return false
	}
	var doc struct {
		Tickets []struct {
			SHA256  string  `json:"sha256"`
			Created float64 `json:"created"`
		} `json:"tickets"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return false
	}
	sum := sha256.Sum256([]byte(ticket))
	digest := hex.EncodeToString(sum[:])
	now := float64(time.Now().Unix())
	for _, row := range doc.Tickets {
		if subtle.ConstantTimeCompare([]byte(row.SHA256), []byte(digest)) == 1 &&
			now-row.Created >= -5 && now-row.Created <= 60 {
			return true
		}
	}
	return false
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
