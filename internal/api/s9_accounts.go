package api

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Teslyar75/Go_Web_Star_Typing/internal/authjwt"
	"github.com/Teslyar75/Go_Web_Star_Typing/internal/store"
)

func init() {
	on("GET", "/api/v1/auth/info", s9AuthInfo)
	on("POST", "/api/v1/auth/register", s9AuthRegister)
	on("POST", "/api/v1/auth/login", s9AuthLogin)
	on("GET", "/api/v1/auth/google/nonce", s9GoogleNonce)
	on("POST", "/api/v1/auth/google", s9GoogleEnter)
	on("POST", "/api/v1/auth/google/link", s9GoogleLink)
	on("POST", "/api/v1/auth/google/unlink", s9GoogleUnlink)
	on("POST", "/api/v1/auth/logout", s9AuthLogout)
	on("GET", "/api/v1/auth/sessions", s9AuthSessions)
	on("POST", "/api/v1/auth/sessions/{sid}/revoke", s9AuthRevoke)
	on("POST", "/api/v1/auth/link-code", s9AuthLinkCode)
	on("POST", "/api/v1/auth/link", s9AuthLink)
	on("POST", "/api/v1/auth/ticket", s9AuthTicket)
	on("POST", "/api/v1/auth/email", s9AuthEmail)
	on("POST", "/api/v1/auth/email/confirm", s9AuthEmailConfirm)
	on("POST", "/api/v1/auth/forgot", s9AuthForgot)
	on("POST", "/api/v1/auth/reset", s9AuthReset)
	on("POST", "/api/v1/auth/password", s9AuthPassword)
	on("GET", "/api/v1/me/summary", s9MeSummary)
	on("GET", "/api/v1/leaderboard", s9Leaderboard)
	on("GET", "/api/v1/accounts/count", s9AccountsCount)
	on("GET", "/api/v1/github", s9GithubState)
	on("POST", "/api/v1/github/start", s9GithubStart)
	on("POST", "/api/v1/github/finish", s9GithubFinish)
	on("DELETE", "/api/v1/github", s9GithubUnlink)
}

var (
	nickRE     = regexp.MustCompile(`^[0-9A-Za-z._-][0-9A-Za-z._\- ]{1,31}$`)
	codeChars  = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
	googleMu   sync.Mutex
	googleKeys map[string]*rsa.PublicKey
	googleAt   time.Time
)

func authFail(code string, status int) error { return herr(status, M{"code": code}) }

func normalizeNick(nick string) string {
	return strings.ToLower(strings.Join(strings.Fields(nick), " "))
}

func validateNick(nick string) string {
	n := strings.Join(strings.Fields(nick), " ")
	if len([]rune(n)) < 2 {
		return "nick_short"
	}
	if len([]rune(n)) > 32 {
		return "nick_long"
	}
	if !nickRE.MatchString(n) {
		return "nick_chars"
	}
	return ""
}

// passwordMin — длина нового пароля, как у кода доступа: на своём компьютере от 4 знаков,
// на открытом сервере, где пароли подбирают, от 8.
func (a *API) passwordMin() int {
	if a.Public {
		return 8
	}
	return 4
}

func (a *API) validatePassword(pw string) string {
	if utf8Len(pw) < a.passwordMin() {
		return "password_short"
	}
	if utf8Len(pw) > 128 {
		return "password_long"
	}
	return ""
}

func utf8Len(s string) int { return len([]rune(s)) }

func mailOn() bool { return envOr("SMTP_HOST", "") != "" }

func googleOn() bool {
	return strings.HasSuffix(envOr("GOOGLE_CLIENT_ID", ""), ".apps.googleusercontent.com")
}

func (c *ctx) tokenSID() string {
	tok := ""
	if ck, err := c.r.Cookie(authjwt.Cookie); err == nil {
		tok = ck.Value
	}
	if tok == "" {
		scheme, t, _ := strings.Cut(c.r.Header.Get("Authorization"), " ")
		if strings.EqualFold(scheme, "bearer") {
			tok = strings.TrimSpace(t)
		}
	}
	claims, ok := authjwt.Parse(tok, c.a.Secret, time.Now())
	if !ok {
		return ""
	}
	return claims.SID
}

func (c *ctx) accountOfPilot(pid int64) (M, error) {
	if pid == 0 {
		return nil, nil
	}
	return c.row(`SELECT a.* FROM accounts a JOIN account_pilots p ON p.account_id=a.id WHERE p.pilot_id=? AND a.deleted_at IS NULL`, pid)
}

func (c *ctx) findAccount(nick string) (M, error) {
	rows, err := c.rows(`SELECT * FROM accounts WHERE deleted_at IS NULL`)
	if err != nil {
		return nil, err
	}
	want := normalizeNick(nick)
	for _, r := range rows {
		if normalizeNick(str(r["nickname"])) == want {
			return r, nil
		}
	}
	return nil, nil
}

func (c *ctx) primaryPilot(accID int64) (*store.Pilot, error) {
	row, err := c.row(`SELECT pilot_id FROM account_pilots WHERE account_id=? ORDER BY is_primary DESC, id LIMIT 1`, accID)
	if err != nil || row == nil {
		return nil, err
	}
	return c.a.DB.PilotByID(c, int64(integer(row["pilot_id"])))
}

func (c *ctx) googleAs(acc M) string {
	if acc == nil {
		return ""
	}
	row, _ := c.row(`SELECT display FROM account_identities WHERE provider='google' AND account_id=?`, acc["id"])
	if row == nil {
		return ""
	}
	return orEmpty(row["display"], "Google")
}

func (c *ctx) issueAccount(acc M, pilot *store.Pilot, client, device string) (M, error) {
	sidBytes := make([]byte, 16)
	_, _ = rand.Read(sidBytes)
	sid := hex.EncodeToString(sidBytes)
	now := time.Now()
	exp := now.Add(90 * 24 * time.Hour)
	if _, err := c.insert(`INSERT INTO account_sessions(account_id, sid, client, device, ip_hash, user_agent, created_at, last_seen_at, expires_at)
		VALUES(?,?,?,?,?,?,?,?,?)`,
		acc["id"], sid, cut(orEmpty(client, "web"), 24), cut(device, 120), "", cut(c.r.UserAgent(), 255),
		store.Stamp(now), store.Stamp(now), store.Stamp(exp)); err != nil {
		return nil, err
	}
	tok, err := authjwt.MakeToken(c.a.Secret, pilot.ID, pilot.AuthEpoch, sid, now)
	if err != nil {
		return nil, err
	}
	maxAge := int((90 * 24 * time.Hour).Seconds())
	ck := &http.Cookie{Name: authjwt.Cookie, Value: tok, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: maxAge}
	if c.r.TLS != nil || c.a.Public {
		ck.Secure = true
	}
	http.SetCookie(c.w, ck)
	sum, err := c.summaryPayload(acc, pilot)
	if err != nil {
		return nil, err
	}
	return M{"token": tok, "sid": sid, "summary": sum}, nil
}

func (c *ctx) summaryPayload(acc M, pilot *store.Pilot) (M, error) {
	rank, lo, hi := store.RankFor(pilot.XP)
	var hiV any
	if hi != nil {
		hiV = *hi
	}
	best, _ := c.row(`SELECT MAX(cpm) AS m, (SELECT cpm FROM typing_sessions WHERE pilot_id=? ORDER BY id DESC LIMIT 1) AS last FROM typing_sessions WHERE pilot_id=?`, pilot.ID, pilot.ID)
	bestCPM, lastCPM := 0, 0
	if best != nil {
		bestCPM, lastCPM = integer(best["m"]), integer(best["last"])
	}
	words, _ := c.count(`SELECT COUNT(*) FROM card_progress WHERE pilot_id=? AND known=1`, pilot.ID)
	achDone, _ := c.count(`SELECT COUNT(*) FROM pilot_achievements WHERE pilot_id=?`, pilot.ID)
	achTotal, _ := c.count(`SELECT COUNT(*) FROM content_achievements`)
	if achTotal == 0 {
		achTotal = achDone
	}
	place := 0
	if pilot.InRating && !pilot.IsGuest {
		n, _ := c.count(`SELECT COUNT(*) FROM pilots WHERE in_rating=1 AND is_guest=0 AND (xp>? OR (xp=? AND id<?))`, pilot.XP, pilot.XP, pilot.ID)
		place = n + 1
	}
	_ = c.exec(`INSERT INTO pilot_summary(pilot_id, account_id, xp, rank_name, rank_lo, rank_hi, rating_points, rating_place, best_cpm, last_cpm, streak_days, last_day, words_known, achievements_done, achievements_total, last_zone, last_lang, updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,0,'',?,?,?,'','',?)
		ON CONFLICT(pilot_id) DO UPDATE SET account_id=excluded.account_id, xp=excluded.xp, rank_name=excluded.rank_name, rank_lo=excluded.rank_lo, rank_hi=excluded.rank_hi,
		rating_points=excluded.rating_points, rating_place=excluded.rating_place, best_cpm=excluded.best_cpm, last_cpm=excluded.last_cpm,
		words_known=excluded.words_known, achievements_done=excluded.achievements_done, achievements_total=excluded.achievements_total, updated_at=excluded.updated_at`,
		pilot.ID, acc["id"], pilot.XP, rank, lo, hiV, pilot.XP, place, bestCPM, lastCPM, words, achDone, achTotal, nowStamp())
	earned, _ := c.rows(`SELECT achievement_id, earned_at, value FROM pilot_achievements WHERE pilot_id=?`, pilot.ID)
	achs := []M{}
	for _, a := range earned {
		achs = append(achs, M{"id": a["achievement_id"], "earned_at": isoTime(a["earned_at"]), "value": a["value"]})
	}
	sessions := []M{}
	if integer(acc["id"]) > 0 {
		rows, _ := c.rows(`SELECT sid, client, device, created_at FROM account_sessions WHERE account_id=? AND revoked_at IS NULL`, acc["id"])
		for _, s := range rows {
			sessions = append(sessions, M{"sid": s["sid"], "client": s["client"], "device": s["device"], "created_at": isoTime(s["created_at"])})
		}
	}
	return M{
		"account": M{"nickname": acc["nickname"], "display_name": orEmpty(acc["display_name"], str(acc["nickname"])),
			"email": acc["email"], "email_verified": truthy(acc["email_verified"]), "is_teacher": truthy(acc["is_teacher"])},
		"pilot": M{"id": pilot.ID, "callsign": pilot.Callsign, "skin": pilot.Skin, "accent": pilot.Accent,
			"avatar": pilot.AvatarData, "interface_language": pilot.InterfaceLanguage, "learning_language": pilot.LearningLanguage},
		"summary": M{"xp": pilot.XP, "rank_name": rank, "rank_lo": lo, "rank_hi": hiV, "rating_points": pilot.XP,
			"rating_place": place, "best_cpm": bestCPM, "last_cpm": lastCPM, "streak_days": 0, "last_day": "",
			"words_known": words, "achievements_done": achDone, "achievements_total": achTotal, "last_zone": "", "last_lang": "",
			"updated_at": isoTime(nowStamp())},
		"achievements": achs, "sessions": sessions,
	}, nil
}

func s9AuthInfo(c *ctx) (any, error) {
	acc, _ := c.accountOfPilot(c.pid())
	pilot, account := "", ""
	if p := c.opt(); p != nil {
		pilot = p.Callsign
	}
	hasPW := true
	if acc != nil {
		account = str(acc["nickname"])
		hasPW = str(acc["password_hash"]) != ""
	}
	gid := ""
	if googleOn() {
		gid = envOr("GOOGLE_CLIENT_ID", "")
	}
	return M{"public": c.a.Public, "mail": mailOn(), "password_min": c.a.passwordMin(), "pilot": pilot, "account": account,
		"google": gid, "google_as": c.googleAs(acc), "has_password": hasPW}, nil
}

func (c *ctx) newPilotForNick(nick string) (*store.Pilot, error) {
	cs := nick
	if utf8Len(cs) > 16 {
		cs = string([]rune(cs)[:16])
	}
	if errc := validateCallsign(cs); errc != "" {
		cs = "Pilot"
	}
	taken, err := c.a.DB.CallsignTaken(c, cs)
	if err != nil {
		return nil, err
	}
	if taken {
		for i := 2; i < 100; i++ {
			cand := cut(cs, 13) + "-" + itoa(i)
			ok, _ := c.a.DB.CallsignTaken(c, cand)
			if !ok {
				cs = cand
				break
			}
		}
	}
	p := &store.Pilot{Callsign: cs, DisplayName: nick, Skin: "spaceship", Accent: "cyan", InterfaceLanguage: "uk"}
	if err := c.a.DB.CreatePilot(c, p); err != nil {
		return nil, err
	}
	return p, nil
}

func s9AuthRegister(c *ctx) (any, error) {
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	nick, pw := str(b["nickname"]), str(b["password"])
	if e := validateNick(nick); e != "" {
		return nil, authFail(e, 400)
	}
	if e := c.a.validatePassword(pw); e != "" {
		return nil, authFail(e, 400)
	}
	if c.a.Public {
		cons := str(b["consent"])
		if cons != "self" && cons != "parent" {
			return nil, authFail("consent_required", 400)
		}
	}
	if acc, _ := c.findAccount(nick); acc != nil {
		return nil, authFail("nick_taken", 409)
	}
	nick = strings.Join(strings.Fields(nick), " ")
	me := c.opt()
	keep := truthy(b["keep_current"])
	var pilot *store.Pilot
	same, _ := c.a.DB.PilotByCallsign(c, nick)
	if keep && me != nil {
		accMe, _ := c.accountOfPilot(me.ID)
		if accMe == nil {
			pilot = me
			if same != nil && same.ID != me.ID {
				return nil, authFail("nick_taken", 409)
			}
		}
	}
	if pilot == nil {
		pilot = same
		if pilot != nil && (me == nil || me.ID != pilot.ID) {
			accP, _ := c.accountOfPilot(pilot.ID)
			if accP != nil {
				return nil, authFail("nick_taken", 409)
			}
			if !authjwt.VerifyPIN(str(b["pin"]), pilot.PINHash) {
				return nil, authFail("bad_pin", 401)
			}
		} else if pilot != nil {
			accP, _ := c.accountOfPilot(pilot.ID)
			if accP != nil {
				return nil, authFail("nick_taken", 409)
			}
		}
	}
	hash, err := authjwt.HashPIN(pw)
	if err != nil {
		return nil, err
	}
	id, err := c.insert(`INSERT INTO accounts(nickname, display_name, email, email_verified, password_hash, pin_hash, is_admin, is_teacher, is_guest, age_consent, accepted_terms_at, last_login_at)
		VALUES(?,?, '', 0, ?, '', 0, 0, 0, ?, ?, ?)`,
		nick, orEmpty(b["display_name"], nick), hash, str(b["consent"]), nowStamp(), nowStamp())
	if err != nil {
		return nil, err
	}
	if pilot == nil {
		pilot, err = c.newPilotForNick(nick)
		if err != nil {
			return nil, err
		}
	} else {
		pilot.IsGuest = false
		_ = c.exec(`UPDATE pilots SET is_guest=0 WHERE id=?`, pilot.ID)
	}
	if _, err := c.insert(`INSERT INTO account_pilots(account_id, pilot_id, role, is_primary) VALUES(?,?, 'owner', 1)`, id, pilot.ID); err != nil {
		return nil, err
	}
	_, _ = c.insert(`INSERT INTO account_audit(account_id, action, detail, client, created_at) VALUES(?,?,?,?,?)`, id, "register", "", orEmpty(b["client"], "web"), nowStamp())
	acc, _ := c.row(`SELECT * FROM accounts WHERE id=?`, id)
	pilot, _ = c.a.DB.PilotByID(c, pilot.ID)
	return c.issueAccount(acc, pilot, str(b["client"]), str(b["device"]))
}

func s9AuthLogin(c *ctx) (any, error) {
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	acc, err := c.findAccount(str(b["nickname"]))
	if err != nil {
		return nil, err
	}
	if acc == nil || !authjwt.VerifyPIN(str(b["password"]), str(acc["password_hash"])) {
		return nil, authFail("bad_credentials", 401)
	}
	_ = c.exec(`UPDATE accounts SET last_login_at=? WHERE id=?`, nowStamp(), acc["id"])
	pilot, err := c.primaryPilot(int64(integer(acc["id"])))
	if err != nil || pilot == nil {
		return nil, authFail("bad_credentials", 401)
	}
	_, _ = c.insert(`INSERT INTO account_audit(account_id, action, detail, client, created_at) VALUES(?,?,?,?,?)`, acc["id"], "login", "", orEmpty(b["client"], "web"), nowStamp())
	return c.issueAccount(acc, pilot, str(b["client"]), str(b["device"]))
}

func s9GoogleNonce(c *ctx) (any, error) {
	if !googleOn() {
		return nil, authFail("google_off", 503)
	}
	nonce := ""
	if ck, err := c.r.Cookie("st_gnonce"); err == nil && len(ck.Value) == 32 {
		nonce = ck.Value
	}
	if nonce == "" {
		b := make([]byte, 24)
		_, _ = rand.Read(b)
		nonce = base64.RawURLEncoding.EncodeToString(b)
		if len(nonce) > 32 {
			nonce = nonce[:32]
		}
		for len(nonce) < 32 {
			nonce += "A"
		}
	}
	http.SetCookie(c.w, &http.Cookie{Name: "st_gnonce", Value: nonce, Path: "/api/v1/auth", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 3600})
	return M{"nonce": nonce}, nil
}

func googleLoadKeys() error {
	googleMu.Lock()
	defer googleMu.Unlock()
	if googleKeys != nil && time.Since(googleAt) < 6*time.Hour {
		return nil
	}
	code, data, err := httpGet("https://www.googleapis.com/oauth2/v3/certs", nil, 10*time.Second, 1<<20)
	if err != nil || code >= 400 {
		return errString("google_down")
	}
	var wrap struct {
		Keys []struct {
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if json.Unmarshal(data, &wrap) != nil {
		return errString("google_down")
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range wrap.Keys {
		nb, err1 := base64.RawURLEncoding.DecodeString(k.N)
		eb, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil {
			continue
		}
		e := 0
		for _, b := range eb {
			e = e<<8 + int(b)
		}
		keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(nb), E: e}
	}
	googleKeys, googleAt = keys, time.Now()
	return nil
}

type googleUser struct {
	Subject, Email, Name string
	Verified             bool
}

func googleVerify(credential, nonce string) (*googleUser, error) {
	if !googleOn() {
		return nil, authFail("google_off", 503)
	}
	parts := strings.Split(credential, ".")
	if len(parts) != 3 {
		return nil, authFail("google_bad", 401)
	}
	headRaw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, authFail("google_bad", 401)
	}
	var head struct {
		Alg, Kid string
	}
	if json.Unmarshal(headRaw, &head) != nil || head.Alg != "RS256" {
		return nil, authFail("google_bad", 401)
	}
	if err := googleLoadKeys(); err != nil {
		return nil, authFail("google_down", 503)
	}
	googleMu.Lock()
	key := googleKeys[head.Kid]
	googleMu.Unlock()
	if key == nil {
		return nil, authFail("google_bad", 401)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, authFail("google_bad", 401)
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if rsa.VerifyPKCS1v15(key, crypto.SHA256, sum[:], sig) != nil {
		return nil, authFail("google_bad", 401)
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, authFail("google_bad", 401)
	}
	var cl M
	if json.Unmarshal(payload, &cl) != nil {
		return nil, authFail("google_bad", 401)
	}
	if str(cl["aud"]) != envOr("GOOGLE_CLIENT_ID", "") {
		return nil, authFail("google_bad", 401)
	}
	iss := str(cl["iss"])
	if iss != "https://accounts.google.com" && iss != "accounts.google.com" {
		return nil, authFail("google_bad", 401)
	}
	if num(cl["exp"])+60 < float64(time.Now().Unix()) {
		return nil, authFail("google_bad", 401)
	}
	if nonce == "" || subtle.ConstantTimeCompare([]byte(str(cl["nonce"])), []byte(nonce)) != 1 {
		return nil, authFail("google_bad", 401)
	}
	return &googleUser{Subject: cut(str(cl["sub"]), 191), Email: cut(str(cl["email"]), 254), Name: cut(str(cl["name"]), 128), Verified: truthy(cl["email_verified"]) || str(cl["email_verified"]) == "true"}, nil
}

func (c *ctx) googleAccount(sub string) (M, error) {
	row, err := c.row(`SELECT account_id FROM account_identities WHERE provider='google' AND subject=?`, sub)
	if err != nil || row == nil {
		return nil, err
	}
	return c.row(`SELECT * FROM accounts WHERE id=? AND deleted_at IS NULL`, row["account_id"])
}

func s9GoogleEnter(c *ctx) (any, error) {
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	nonce := ""
	if ck, err := c.r.Cookie("st_gnonce"); err == nil {
		nonce = ck.Value
	}
	user, err := googleVerify(str(b["credential"]), nonce)
	if err != nil {
		return nil, err
	}
	acc, err := c.googleAccount(user.Subject)
	if err != nil {
		return nil, err
	}
	if acc != nil {
		pilot, err := c.primaryPilot(int64(integer(acc["id"])))
		if err != nil || pilot == nil {
			return nil, authFail("google_bad", 401)
		}
		http.SetCookie(c.w, &http.Cookie{Name: "st_gnonce", Value: "", Path: "/api/v1/auth", MaxAge: -1})
		return c.issueAccount(acc, pilot, str(b["client"]), str(b["device"]))
	}
	if strings.TrimSpace(str(b["nickname"])) == "" {
		sug := user.Name
		if sug == "" {
			sug = strings.Split(user.Email, "@")[0]
		}
		return M{"new": true, "nickname": sug, "email": user.Email}, nil
	}
	b["password"] = "google-no-password"
	// register without password: create account with empty hash
	nick := str(b["nickname"])
	if e := validateNick(nick); e != "" {
		return nil, authFail(e, 400)
	}
	if c.a.Public {
		cons := str(b["consent"])
		if cons != "self" && cons != "parent" {
			return nil, authFail("consent_required", 400)
		}
	}
	if acc, _ := c.findAccount(nick); acc != nil {
		return nil, authFail("nick_taken", 409)
	}
	id, err := c.insert(`INSERT INTO accounts(nickname, display_name, email, email_verified, password_hash, pin_hash, is_admin, is_teacher, is_guest, age_consent, accepted_terms_at, last_login_at)
		VALUES(?,?,?,?, '', '', 0, 0, 0, ?, ?, ?)`,
		strings.Join(strings.Fields(nick), " "), nick, user.Email, b2i(user.Verified), str(b["consent"]), nowStamp(), nowStamp())
	if err != nil {
		return nil, err
	}
	pilot, err := c.newPilotForNick(nick)
	if err != nil {
		return nil, err
	}
	_, _ = c.insert(`INSERT INTO account_pilots(account_id, pilot_id, role, is_primary) VALUES(?,?, 'owner', 1)`, id, pilot.ID)
	_, _ = c.insert(`INSERT INTO account_identities(account_id, provider, subject, display) VALUES(?,'google',?,?)`, id, user.Subject, orEmpty(user.Email, "Google"))
	acc, _ = c.row(`SELECT * FROM accounts WHERE id=?`, id)
	http.SetCookie(c.w, &http.Cookie{Name: "st_gnonce", Value: "", Path: "/api/v1/auth", MaxAge: -1})
	return c.issueAccount(acc, pilot, str(b["client"]), str(b["device"]))
}

func (c *ctx) requireAccount() (M, error) {
	if _, err := c.me(); err != nil {
		return nil, authFail("login_required", 401)
	}
	acc, err := c.accountOfPilot(c.pid())
	if err != nil {
		return nil, err
	}
	if acc == nil {
		return nil, authFail("no_account", 409)
	}
	return acc, nil
}

func s9GoogleLink(c *ctx) (any, error) {
	acc, err := c.requireAccount()
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	if !authjwt.VerifyPIN(str(b["password"]), str(acc["password_hash"])) {
		return nil, herr(403, M{"code": "bad_password"})
	}
	nonce := ""
	if ck, err := c.r.Cookie("st_gnonce"); err == nil {
		nonce = ck.Value
	}
	user, err := googleVerify(str(b["credential"]), nonce)
	if err != nil {
		return nil, err
	}
	other, _ := c.googleAccount(user.Subject)
	if other != nil && integer(other["id"]) != integer(acc["id"]) {
		return nil, authFail("google_taken", 409)
	}
	if _, err := c.insert(`INSERT INTO account_identities(account_id, provider, subject, display) VALUES(?,'google',?,?)`, acc["id"], user.Subject, orEmpty(user.Email, "Google")); err != nil {
		return nil, err
	}
	return M{"google_as": orEmpty(user.Email, "Google")}, nil
}

func s9GoogleUnlink(c *ctx) (any, error) {
	acc, err := c.requireAccount()
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	if str(acc["password_hash"]) == "" {
		return nil, authFail("need_password", 409)
	}
	if !authjwt.VerifyPIN(str(b["password"]), str(acc["password_hash"])) {
		return nil, herr(403, M{"code": "bad_password"})
	}
	_ = c.exec(`DELETE FROM account_identities WHERE provider='google' AND account_id=?`, acc["id"])
	return M{"google_as": ""}, nil
}

func s9AuthLogout(c *ctx) (any, error) {
	acc, _ := c.accountOfPilot(c.pid())
	if acc != nil {
		if sid := c.tokenSID(); sid != "" {
			_ = c.exec(`UPDATE account_sessions SET revoked_at=? WHERE sid=? AND account_id=?`, nowStamp(), sid, acc["id"])
		}
	}
	clearCookie(c.w)
	return M{"ok": true}, nil
}

func s9AuthSessions(c *ctx) (any, error) {
	acc, err := c.requireAccount()
	if err != nil {
		return nil, err
	}
	sid := c.tokenSID()
	rows, err := c.rows(`SELECT * FROM account_sessions WHERE account_id=? AND revoked_at IS NULL ORDER BY id`, acc["id"])
	if err != nil {
		return nil, err
	}
	out := []M{}
	for _, s := range rows {
		out = append(out, M{"sid": s["sid"], "client": s["client"], "device": s["device"], "current": str(s["sid"]) == sid,
			"created_at": isoTime(s["created_at"]), "last_seen_at": isoTime(s["last_seen_at"])})
	}
	return M{"sessions": out}, nil
}

func s9AuthRevoke(c *ctx) (any, error) {
	acc, err := c.requireAccount()
	if err != nil {
		return nil, err
	}
	sid := c.param("sid")
	row, err := c.row(`SELECT id FROM account_sessions WHERE sid=? AND account_id=? AND revoked_at IS NULL`, sid, acc["id"])
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, authFail("no_session", 404)
	}
	_ = c.exec(`UPDATE account_sessions SET revoked_at=? WHERE sid=?`, nowStamp(), sid)
	return M{"ok": true}, nil
}

func makeCode(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	out := make([]byte, n)
	for i := 0; i < n; i++ {
		out[i] = codeChars[int(b[i])%len(codeChars)]
	}
	return string(out)
}

func (c *ctx) putCode(accID int64, purpose string, minutes int, pilotID any) (string, error) {
	code := makeCode(8)
	exp := time.Now().Add(time.Duration(minutes) * time.Minute)
	_, err := c.insert(`INSERT INTO account_link_codes(code, account_id, pilot_id, purpose, created_at, expires_at) VALUES(?,?,?,?,?,?)`,
		code, accID, pilotID, purpose, nowStamp(), store.Stamp(exp))
	return code, err
}

func s9AuthLinkCode(c *ctx) (any, error) {
	acc, err := c.requireAccount()
	if err != nil {
		return nil, err
	}
	code, err := c.putCode(int64(integer(acc["id"])), "link", 30, nil)
	if err != nil {
		return nil, err
	}
	return M{"code": code, "expires_minutes": 30}, nil
}

func cleanCode(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (c *ctx) useCode(code, purpose string, accID int64) (M, error) {
	code = cleanCode(code)
	row, err := c.row(`SELECT * FROM account_link_codes WHERE code=? AND purpose=? AND used_at IS NULL`, code, purpose)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, authFail("bad_code", 401)
	}
	if accID != 0 && integer(row["account_id"]) != int(accID) {
		return nil, authFail("bad_code", 401)
	}
	exp := store.ParseStamp(str(row["expires_at"]))
	if !exp.IsZero() && time.Now().After(exp) {
		return nil, authFail("bad_code", 401)
	}
	_ = c.exec(`UPDATE account_link_codes SET used_at=? WHERE id=?`, nowStamp(), row["id"])
	return row, nil
}

func s9AuthLink(c *ctx) (any, error) {
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	row, err := c.useCode(str(b["code"]), "link", 0)
	if err != nil {
		return nil, err
	}
	acc, err := c.row(`SELECT * FROM accounts WHERE id=?`, row["account_id"])
	if err != nil || acc == nil {
		return nil, authFail("bad_code", 401)
	}
	pilot, err := c.primaryPilot(int64(integer(acc["id"])))
	if err != nil || pilot == nil {
		return nil, authFail("bad_code", 401)
	}
	return c.issueAccount(acc, pilot, str(b["client"]), str(b["device"]))
}

func s9AuthTicket(c *ctx) (any, error) {
	acc, err := c.requireAccount()
	if err != nil {
		return nil, err
	}
	code, err := c.putCode(int64(integer(acc["id"])), "login", 2, c.pid())
	if err != nil {
		return nil, err
	}
	cs := ""
	if p := c.opt(); p != nil {
		cs = p.Callsign
	}
	return M{"callsign": cs, "ticket": code}, nil
}

func (c *ctx) confirmOwner(acc M, password, google string) error {
	if str(acc["password_hash"]) != "" || google == "" {
		if !authjwt.VerifyPIN(password, str(acc["password_hash"])) {
			return herr(403, M{"code": "bad_password"})
		}
		return nil
	}
	row, _ := c.row(`SELECT subject FROM account_identities WHERE provider='google' AND account_id=?`, acc["id"])
	nonce := ""
	if ck, err := c.r.Cookie("st_gnonce"); err == nil {
		nonce = ck.Value
	}
	user, err := googleVerify(google, nonce)
	if err != nil || row == nil || user.Subject != str(row["subject"]) {
		return herr(403, M{"code": "google_other"})
	}
	return nil
}

func validEmail(s string) bool {
	return strings.Contains(s, "@") && strings.Contains(s, ".") && len(s) <= 254
}

func s9AuthEmail(c *ctx) (any, error) {
	acc, err := c.requireAccount()
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	if err := c.confirmOwner(acc, str(b["password"]), str(b["google"])); err != nil {
		return nil, err
	}
	addr := strings.TrimSpace(str(b["email"]))
	if addr != "" && !validEmail(addr) {
		return nil, authFail("bad_email", 400)
	}
	if addr != "" && !mailOn() {
		return nil, authFail("mail_off", 503)
	}
	_ = c.exec(`UPDATE accounts SET email=?, email_verified=0 WHERE id=?`, addr, acc["id"])
	if addr != "" {
		_, _ = c.putCode(int64(integer(acc["id"])), "email", 60, nil)
	}
	return M{"email": addr, "verified": false}, nil
}

func s9AuthEmailConfirm(c *ctx) (any, error) {
	acc, err := c.requireAccount()
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	if _, err := c.useCode(str(b["code"]), "email", int64(integer(acc["id"]))); err != nil {
		return nil, herr(400, M{"code": "bad_code"})
	}
	_ = c.exec(`UPDATE accounts SET email_verified=1 WHERE id=?`, acc["id"])
	return M{"email": acc["email"], "verified": true}, nil
}

func s9AuthForgot(c *ctx) (any, error) {
	if !mailOn() {
		return nil, authFail("mail_off", 503)
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	acc, _ := c.findAccount(str(b["nickname"]))
	if acc != nil && str(acc["email"]) != "" && truthy(acc["email_verified"]) {
		_, _ = c.putCode(int64(integer(acc["id"])), "reset", 30, nil)
	}
	return M{"ok": true, "expires_minutes": 30}, nil
}

func s9AuthReset(c *ctx) (any, error) {
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	if e := c.a.validatePassword(str(b["password"])); e != "" {
		return nil, authFail(e, 400)
	}
	acc, _ := c.findAccount(str(b["nickname"]))
	if acc == nil {
		return nil, authFail("bad_code", 401)
	}
	if _, err := c.useCode(str(b["code"]), "reset", int64(integer(acc["id"]))); err != nil {
		return nil, err
	}
	return c.setAccountPassword(acc, str(b["password"]), "reset_password")
}

func (c *ctx) setAccountPassword(acc M, pw, action string) (any, error) {
	if e := c.a.validatePassword(pw); e != "" {
		return nil, authFail(e, 400)
	}
	hash, err := authjwt.HashPIN(pw)
	if err != nil {
		return nil, err
	}
	_ = c.exec(`UPDATE accounts SET password_hash=? WHERE id=?`, hash, acc["id"])
	_ = c.exec(`UPDATE account_sessions SET revoked_at=? WHERE account_id=? AND revoked_at IS NULL`, nowStamp(), acc["id"])
	rows, _ := c.rows(`SELECT pilot_id FROM account_pilots WHERE account_id=?`, acc["id"])
	for _, r := range rows {
		_ = c.exec(`UPDATE pilots SET auth_epoch=auth_epoch+1 WHERE id=?`, r["pilot_id"])
		if c.a.Public {
			_ = c.exec(`UPDATE pilots SET pin_hash='' WHERE id=?`, r["pilot_id"])
		}
	}
	_, _ = c.insert(`INSERT INTO account_audit(account_id, action, detail, client, created_at) VALUES(?,?,?,?,?)`, acc["id"], action, "", "api", nowStamp())
	pilot, err := c.primaryPilot(int64(integer(acc["id"])))
	if err != nil || pilot == nil {
		return nil, authFail("bad_credentials", 401)
	}
	acc, _ = c.row(`SELECT * FROM accounts WHERE id=?`, acc["id"])
	return c.issueAccount(acc, pilot, "web", "")
}

func s9AuthPassword(c *ctx) (any, error) {
	acc, err := c.requireAccount()
	if err != nil {
		return nil, err
	}
	b, err := c.body()
	if err != nil {
		return nil, err
	}
	if err := c.confirmOwner(acc, str(b["old"]), str(b["google"])); err != nil {
		return nil, err
	}
	return c.setAccountPassword(acc, str(b["new"]), "change_password")
}

func s9MeSummary(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, authFail("login_required", 401)
	}
	acc, _ := c.accountOfPilot(p.ID)
	if acc == nil {
		acc = M{"id": -p.ID, "nickname": p.Callsign, "display_name": orEmpty(p.DisplayName, p.Callsign), "email": "", "email_verified": 0, "is_teacher": b2i(p.IsTeacher)}
	}
	return c.summaryPayload(acc, p)
}

func s9Leaderboard(c *ctx) (any, error) {
	if c.a.Public && c.opt() == nil {
		return nil, authFail("login_required", 401)
	}
	lim := clamp(c.qi("limit", 50), 1, 200)
	rows, err := c.rows(`SELECT id, callsign, xp FROM pilots WHERE in_rating=1 AND is_guest=0 ORDER BY xp DESC, id LIMIT ?`, lim)
	if err != nil {
		return nil, err
	}
	leaders := []M{}
	for i, p := range rows {
		rank, _, _ := store.RankFor(integer(p["xp"]))
		best, _ := c.row(`SELECT MAX(cpm) AS m FROM typing_sessions WHERE pilot_id=?`, p["id"])
		done, _ := c.count(`SELECT COUNT(*) FROM pilot_achievements WHERE pilot_id=?`, p["id"])
		bestCPM := 0
		if best != nil {
			bestCPM = integer(best["m"])
		}
		leaders = append(leaders, M{"place": i + 1, "callsign": p["callsign"], "rank_name": rank, "xp": integer(p["xp"]), "best_cpm": bestCPM, "achievements_done": done})
	}
	return M{"total": len(leaders), "leaders": leaders}, nil
}

func (c *ctx) githubState() (M, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	row, _ := c.row(`SELECT github_login FROM pilots WHERE id=?`, p.ID)
	login := ""
	if row != nil {
		login = str(row["github_login"])
	}
	return M{"enabled": envOr("GITHUB_CLIENT_ID", "") != "", "login": login, "developer": c.isDeveloper(), "repo": envOr("GITHUB_REPO", "Teslyar75/My_Stamina")}, nil
}

func s9GithubState(c *ctx) (any, error) { return c.githubState() }

func s9GithubStart(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	if envOr("GITHUB_CLIENT_ID", "") == "" {
		return nil, authFail("github_off", 503)
	}
	if p.IsGuest {
		return nil, authFail("guest", 403)
	}
	code, data, err := httpJSON("POST", "https://github.com/login/device/code", map[string]string{"Accept": "application/json"}, M{"client_id": envOr("GITHUB_CLIENT_ID", "")}, 10*time.Second)
	if err != nil || code >= 400 {
		return nil, authFail("github_down", 502)
	}
	var m M
	if json.Unmarshal(data, &m) != nil || str(m["user_code"]) == "" {
		return nil, authFail("github_down", 502)
	}
	wait := integer(m["expires_in"])
	if wait == 0 {
		wait = 900
	}
	_ = c.exec(`INSERT INTO github_logins(pilot_id, device_secret, until) VALUES(?,?,?)
		ON CONFLICT(pilot_id) DO UPDATE SET device_secret=excluded.device_secret, until=excluded.until`,
		p.ID, str(m["device_code"]), time.Now().Unix()+int64(wait))
	interval := integer(m["interval"])
	if interval == 0 {
		interval = 5
	}
	return M{"code": m["user_code"], "url": "https://github.com/login/device", "interval": interval, "expires": wait}, nil
}

func s9GithubFinish(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	row, err := c.row(`SELECT * FROM github_logins WHERE pilot_id=?`, p.ID)
	if err != nil {
		return nil, err
	}
	if row == nil || int64(integer(row["until"])) < time.Now().Unix() {
		return nil, authFail("expired", 410)
	}
	_, data, err := httpJSON("POST", "https://github.com/login/oauth/access_token", map[string]string{"Accept": "application/json"}, M{
		"client_id": envOr("GITHUB_CLIENT_ID", ""), "device_code": row["device_secret"],
		"grant_type": "urn:ietf:params:oauth:grant-type:device_code",
	}, 10*time.Second)
	if err != nil {
		return nil, authFail("github_down", 502)
	}
	var m M
	_ = json.Unmarshal(data, &m)
	if str(m["error"]) == "authorization_pending" || str(m["error"]) == "slow_down" {
		iv := integer(m["interval"])
		if iv == 0 {
			iv = 5
		}
		return M{"wait": iv}, nil
	}
	if str(m["access_token"]) == "" {
		_ = c.exec(`DELETE FROM github_logins WHERE pilot_id=?`, p.ID)
		code := "expired"
		if str(m["error"]) == "access_denied" {
			code = "denied"
		}
		return nil, authFail(code, 410)
	}
	_, udata, err := httpGet("https://api.github.com/user", map[string]string{"Authorization": "Bearer " + str(m["access_token"]), "Accept": "application/json", "User-Agent": "StarTyping"}, 10*time.Second, 1<<20)
	if err != nil {
		return nil, authFail("github_down", 502)
	}
	var user M
	_ = json.Unmarshal(udata, &user)
	login := str(user["login"])
	repo := envOr("GITHUB_REPO", "Teslyar75/My_Stamina")
	st, _, _ := httpGet("https://api.github.com/repos/"+repo+"/assignees/"+login, map[string]string{"Accept": "application/json", "User-Agent": "StarTyping"}, 10*time.Second, 1<<20)
	ok := st == 204 || st == 200
	_ = c.exec(`UPDATE pilots SET github_login='', github_ok=0 WHERE github_login=? AND id!=?`, login, p.ID)
	_ = c.exec(`UPDATE pilots SET github_login=?, github_ok=?, github_checked=? WHERE id=?`, login, b2i(ok), time.Now().Unix(), p.ID)
	_ = c.exec(`DELETE FROM github_logins WHERE pilot_id=?`, p.ID)
	return c.githubState()
}

func s9GithubUnlink(c *ctx) (any, error) {
	p, err := c.me()
	if err != nil {
		return nil, err
	}
	_ = c.exec(`UPDATE pilots SET github_login='', github_ok=0 WHERE id=?`, p.ID)
	_ = c.exec(`DELETE FROM github_logins WHERE pilot_id=?`, p.ID)
	return c.githubState()
}

// s9AccountsCount — счётчик в окне входа: всего с аккаунтом и сейчас в сети. Только числа, вход не нужен.
func s9AccountsCount(c *ctx) (any, error) {
	if !orionRateOK("count:"+c.client(), 60, time.Minute) {
		return nil, herr(429, "rate_limited")
	}
	const alive = ` FROM accounts a WHERE a.deleted_at IS NULL AND a.is_guest=0`
	all, err := c.count(`SELECT COUNT(*)` + alive)
	if err != nil {
		return nil, err
	}
	online, err := c.count(`SELECT COUNT(*)`+alive+` AND EXISTS(SELECT 1 FROM account_sessions s WHERE s.account_id=a.id AND s.revoked_at IS NULL AND s.last_seen_at>=?)`,
		store.Stamp(time.Now().Add(-5*time.Minute)))
	if err != nil {
		return nil, err
	}
	return M{"accounts": all, "online": online}, nil
}
