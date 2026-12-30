package api

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func init() {
	on("GET", "/api/tts/voices", s9TTSVoices)
	on("GET", "/api/tts", s9TTS)
}

var ttsVoices = []M{
	{"id": "en-US-AriaNeural", "lang": "en", "accent": "US", "gender": "F", "name": "Aria"},
	{"id": "en-US-JennyNeural", "lang": "en", "accent": "US", "gender": "F", "name": "Jenny"},
	{"id": "en-US-EmmaNeural", "lang": "en", "accent": "US", "gender": "F", "name": "Emma"},
	{"id": "en-US-AvaNeural", "lang": "en", "accent": "US", "gender": "F", "name": "Ava"},
	{"id": "en-US-GuyNeural", "lang": "en", "accent": "US", "gender": "M", "name": "Guy"},
	{"id": "en-US-BrianNeural", "lang": "en", "accent": "US", "gender": "M", "name": "Brian"},
	{"id": "en-US-ChristopherNeural", "lang": "en", "accent": "US", "gender": "M", "name": "Christopher"},
	{"id": "en-GB-SoniaNeural", "lang": "en", "accent": "UK", "gender": "F", "name": "Sonia"},
	{"id": "en-GB-LibbyNeural", "lang": "en", "accent": "UK", "gender": "F", "name": "Libby"},
	{"id": "en-GB-RyanNeural", "lang": "en", "accent": "UK", "gender": "M", "name": "Ryan"},
	{"id": "en-GB-ThomasNeural", "lang": "en", "accent": "UK", "gender": "M", "name": "Thomas"},
	{"id": "en-AU-NatashaNeural", "lang": "en", "accent": "AU", "gender": "F", "name": "Natasha"},
	{"id": "en-AU-WilliamMultilingualNeural", "lang": "en", "accent": "AU", "gender": "M", "name": "William"},
	{"id": "en-CA-ClaraNeural", "lang": "en", "accent": "CA", "gender": "F", "name": "Clara"},
	{"id": "en-IE-EmilyNeural", "lang": "en", "accent": "IE", "gender": "F", "name": "Emily"},
	{"id": "en-IN-NeerjaNeural", "lang": "en", "accent": "IN", "gender": "F", "name": "Neerja"},
	{"id": "ru-RU-SvetlanaNeural", "lang": "ru", "accent": "RU", "gender": "F", "name": "Светлана"},
	{"id": "ru-RU-DmitryNeural", "lang": "ru", "accent": "RU", "gender": "M", "name": "Дмитрий"},
	{"id": "uk-UA-PolinaNeural", "lang": "uk", "accent": "UA", "gender": "F", "name": "Поліна"},
	{"id": "uk-UA-OstapNeural", "lang": "uk", "accent": "UA", "gender": "M", "name": "Остап"},
	{"id": "de-DE-KatjaNeural", "lang": "de", "accent": "DE", "gender": "F", "name": "Katja"},
	{"id": "de-DE-ConradNeural", "lang": "de", "accent": "DE", "gender": "M", "name": "Conrad"},
	{"id": "de-DE-AmalaNeural", "lang": "de", "accent": "DE", "gender": "F", "name": "Amala"},
	{"id": "fr-FR-DeniseNeural", "lang": "fr", "accent": "FR", "gender": "F", "name": "Denise"},
	{"id": "fr-FR-HenriNeural", "lang": "fr", "accent": "FR", "gender": "M", "name": "Henri"},
	{"id": "es-ES-ElviraNeural", "lang": "es", "accent": "ES", "gender": "F", "name": "Elvira"},
	{"id": "es-ES-AlvaroNeural", "lang": "es", "accent": "ES", "gender": "M", "name": "Alvaro"},
	{"id": "it-IT-ElsaNeural", "lang": "it", "accent": "IT", "gender": "F", "name": "Elsa"},
	{"id": "it-IT-IsabellaNeural", "lang": "it", "accent": "IT", "gender": "F", "name": "Isabella"},
	{"id": "it-IT-DiegoNeural", "lang": "it", "accent": "IT", "gender": "M", "name": "Diego"},
}

var ttsVoiceIDs = func() map[string]bool {
	m := map[string]bool{}
	for _, v := range ttsVoices {
		m[str(v["id"])] = true
	}
	return m
}()

var ttsDefaults = M{
	"en": "en-US-AriaNeural", "ru": "ru-RU-SvetlanaNeural", "uk": "uk-UA-PolinaNeural",
	"de": "de-DE-KatjaNeural", "fr": "fr-FR-DeniseNeural", "es": "es-ES-ElviraNeural", "it": "it-IT-ElsaNeural",
}

func ttsRateStr(rate float64) string {
	if rate < 0.5 {
		rate = 0.5
	}
	if rate > 2 {
		rate = 2
	}
	pct := int((rate-1)*100 + 0.5)
	if rate < 1 {
		pct = int((rate-1)*100 - 0.5)
	}
	return fmt.Sprintf("%+d%%", pct)
}

func ttsCacheKey(text, voice string, rate float64) string {
	sum := sha1.Sum([]byte(voice + "|" + ttsRateStr(rate) + "|" + text))
	return hex.EncodeToString(sum[:])
}

func s9TTSVoices(c *ctx) (any, error) {
	return M{"voices": ttsVoices, "defaults": ttsDefaults}, nil
}

func s9TTS(c *ctx) (any, error) {
	text := strings.TrimSpace(c.q("text"))
	if text == "" {
		return nil, herr(400, "empty text")
	}
	if len([]rune(text)) > 1000 {
		return nil, herr(422, "text too long")
	}
	voice := orEmpty(c.q("voice"), "en-US-AriaNeural")
	if voice == "en-US-AndrewNeural" { // Microsoft больше не отдаёт этот голос
		voice = "en-US-BrianNeural"
	}
	if !ttsVoiceIDs[voice] {
		return nil, herr(400, "unknown voice")
	}
	rate := 1.0
	if s := c.q("rate"); s != "" {
		rate = num(s)
	}
	if rate < 0.5 || rate > 2 {
		return nil, herr(422, "bad rate")
	}
	dir := ttsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, herr(503, "tts unavailable: cache")
	}
	out := filepath.Join(dir, ttsCacheKey(text, voice, rate)+".mp3")
	if b, err := os.ReadFile(out); err == nil && len(b) > 0 {
		writeBytes(c, 200, "audio/mpeg", b, map[string]string{"Cache-Control": "public, max-age=31536000"})
		return handled, nil
	}
	part, err := os.CreateTemp(dir, "*.part")
	if err != nil {
		return nil, herr(503, "tts unavailable: cache")
	}
	_ = part.Close()
	defer os.Remove(part.Name())
	if err := c.ttsSynth(text, voice, rate, part.Name()); err != nil {
		return nil, herr(503, "tts unavailable: "+err.Error())
	}
	audio, err := os.ReadFile(part.Name())
	if err != nil || len(audio) == 0 {
		return nil, herr(503, "tts unavailable: empty")
	}
	_ = os.Rename(part.Name(), out)
	writeBytes(c, 200, "audio/mpeg", audio, map[string]string{"Cache-Control": "public, max-age=31536000"})
	return handled, nil
}

// ttsProgram ищет edge-tts — тот же компонент, которым озвучивает Python-версия: EDGE_TTS, рядом с
// программой, в окружении десктопа (DESKTOP_DATA_DIR) или в PATH. Правила сервиса голосов меняются,
// их держит сам edge-tts: его обновляют без пересборки программы.
func (c *ctx) ttsProgram() string {
	name, bin := "edge-tts", "bin"
	if runtime.GOOS == "windows" {
		name, bin = "edge-tts.exe", "Scripts"
	}
	var try []string
	if own := os.Getenv("EDGE_TTS"); own != "" {
		try = append(try, own)
	}
	if exe, err := os.Executable(); err == nil {
		try = append(try, filepath.Join(filepath.Dir(exe), "tools", name))
	}
	if c.a.Desktop != "" {
		try = append(try, filepath.Join(c.a.Desktop, ".venv", bin, name))
	}
	for _, p := range try {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	p, _ := exec.LookPath(name)
	return p
}

// ttsSlots — не больше трёх озвучек сразу: каждая — отдельная программа.
var ttsSlots = make(chan struct{}, 3)

func (c *ctx) ttsSynth(text, voice string, rate float64, out string) error {
	program := c.ttsProgram()
	if program == "" {
		return errString("no edge-tts")
	}
	limit, stop := context.WithTimeout(c, 30*time.Second)
	defer stop()
	select {
	case ttsSlots <- struct{}{}:
		defer func() { <-ttsSlots }()
	case <-limit.Done():
		return errString("busy")
	}
	cmd := exec.CommandContext(limit, program, "--voice", voice, "--rate="+ttsRateStr(rate), "--text="+text, "--write-media", out)
	hideWindow(cmd)
	err := cmd.Run()
	if err != nil && limit.Err() == nil { // сервис иногда не отдаёт звук с первого раза
		cmd = exec.CommandContext(limit, program, cmd.Args[1:]...)
		hideWindow(cmd)
		err = cmd.Run()
	}
	if err != nil {
		return errString("network")
	}
	return nil
}
