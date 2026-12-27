package api

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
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
	{"id": "en-US-AndrewNeural", "lang": "en", "accent": "US", "gender": "M", "name": "Andrew"},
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
	audio, err := ttsSynth(text, voice, rate)
	if err != nil || len(audio) == 0 {
		name := "unavailable"
		if err != nil {
			name = err.Error()
		}
		return nil, herr(503, "tts unavailable: "+name)
	}
	tmp := out + ".part"
	if err := os.WriteFile(tmp, audio, 0o644); err != nil {
		return nil, herr(503, "tts unavailable: cache")
	}
	_ = os.Rename(tmp, out)
	writeBytes(c, 200, "audio/mpeg", audio, map[string]string{"Cache-Control": "public, max-age=31536000"})
	return handled, nil
}

const ttsToken = "6A5AA1D4EAFF4E9FB37E23D68491D6F4"

func ttsGEC() string {
	ticks := time.Now().UTC().Unix() + 11644473600
	ticks -= ticks % 300
	ticks *= 10_000_000
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d%s", ticks, ttsToken)))
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

func ttsSynth(text, voice string, rate float64) ([]byte, error) {
	host := "speech.platform.bing.com"
	path := "/consumer/speech/synthesize/readaloud/edge/v1?TrustedClientToken=" + ttsToken +
		"&Sec-MS-GEC=" + ttsGEC() + "&Sec-MS-GEC-Version=1-130.0.2849.68"
	dialer := &net.Dialer{Timeout: 12 * time.Second}
	raw, err := tls.DialWithDialer(dialer, "tcp", host+":443", &tls.Config{ServerName: host})
	if err != nil {
		return nil, errString("network")
	}
	defer raw.Close()
	_ = raw.SetDeadline(time.Now().Add(25 * time.Second))
	key := make([]byte, 16)
	_, _ = rand.Read(key)
	wsKey := base64.StdEncoding.EncodeToString(key)
	req := "GET " + path + " HTTP/1.1\r\nHost: " + host + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + wsKey + "\r\nSec-WebSocket-Version: 13\r\n" +
		"Origin: chrome-extension://jdiccldimpdaibmpdkjnbmckianbfold\r\n" +
		"User-Agent: Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36 Edg/130.0.0.0\r\n\r\n"
	if _, err := raw.Write([]byte(req)); err != nil {
		return nil, errString("network")
	}
	br := bufio.NewReader(raw)
	status, err := br.ReadString('\n')
	if err != nil || !strings.Contains(status, "101") {
		return nil, errString("handshake")
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return nil, errString("handshake")
		}
		if line == "\r\n" {
			break
		}
	}
	conn := &ttsWS{c: raw, r: br}
	ts := time.Now().UTC().Format("Mon Jan 02 2006 15:04:05 GMT+0000 (Coordinated Universal Time)")
	cfg := "X-Timestamp:" + ts + "\r\nContent-Type:application/json; charset=utf-8\r\nPath:speech.config\r\n\r\n" +
		`{"context":{"synthesis":{"audio":{"metadataoptions":{"sentenceBoundaryEnabled":"false","wordBoundaryEnabled":"false"},"outputFormat":"audio-24khz-48kbitrate-mono-mp3"}}}}`
	if err := conn.writeText(cfg); err != nil {
		return nil, errString("network")
	}
	rid := ttsUUID()
	ssml := "<speak version='1.0' xmlns='http://www.w3.org/2001/10/synthesis' xml:lang='en-US'><voice name='" + voice +
		"'><prosody pitch='+0Hz' rate='" + ttsRateStr(rate) + "' volume='+0%'>" + ttsEscape(text) + "</prosody></voice></speak>"
	msg := "X-RequestId:" + rid + "\r\nContent-Type:application/ssml+xml\r\nX-Timestamp:" + ts + "\r\nPath:ssml\r\n\r\n" + ssml
	if err := conn.writeText(msg); err != nil {
		return nil, errString("network")
	}
	var audio []byte
	for {
		op, data, err := conn.read()
		if err != nil {
			if len(audio) > 0 {
				return audio, nil
			}
			return nil, errString("network")
		}
		if op == 8 {
			break
		}
		if op == 2 {
			if len(data) < 2 {
				continue
			}
			n := int(binary.BigEndian.Uint16(data[:2]))
			if 2+n > len(data) {
				continue
			}
			hdr := string(data[2 : 2+n])
			if strings.Contains(hdr, "Path:audio") {
				audio = append(audio, data[2+n:]...)
			}
			continue
		}
		if op == 1 && strings.Contains(string(data), "Path:turn.end") {
			break
		}
	}
	if len(audio) == 0 {
		return nil, errString("empty")
	}
	return audio, nil
}

func ttsEscape(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

func ttsUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return hex.EncodeToString(b)
}

type ttsWS struct {
	c net.Conn
	r *bufio.Reader
}

func (w *ttsWS) writeText(s string) error {
	payload := []byte(s)
	mask := make([]byte, 4)
	_, _ = rand.Read(mask)
	var hdr []byte
	n := len(payload)
	if n < 126 {
		hdr = []byte{0x81, byte(0x80 | n)}
	} else if n < 65536 {
		hdr = []byte{0x81, 0x80 | 126, byte(n >> 8), byte(n)}
	} else {
		hdr = make([]byte, 10)
		hdr[0], hdr[1] = 0x81, 0x80|127
		binary.BigEndian.PutUint64(hdr[2:], uint64(n))
	}
	masked := make([]byte, n)
	for i := 0; i < n; i++ {
		masked[i] = payload[i] ^ mask[i%4]
	}
	_, err := w.c.Write(append(append(hdr, mask...), masked...))
	return err
}

func (w *ttsWS) read() (int, []byte, error) {
	h := make([]byte, 2)
	if _, err := io.ReadFull(w.r, h); err != nil {
		return 0, nil, err
	}
	op := int(h[0] & 0x0f)
	n := int(h[1] & 0x7f)
	masked := h[1]&0x80 != 0
	if n == 126 {
		b := make([]byte, 2)
		if _, err := io.ReadFull(w.r, b); err != nil {
			return 0, nil, err
		}
		n = int(binary.BigEndian.Uint16(b))
	} else if n == 127 {
		b := make([]byte, 8)
		if _, err := io.ReadFull(w.r, b); err != nil {
			return 0, nil, err
		}
		n = int(binary.BigEndian.Uint64(b))
	}
	var mask []byte
	if masked {
		mask = make([]byte, 4)
		if _, err := io.ReadFull(w.r, mask); err != nil {
			return 0, nil, err
		}
	}
	data := make([]byte, n)
	if _, err := io.ReadFull(w.r, data); err != nil {
		return 0, nil, err
	}
	if masked {
		for i := 0; i < n; i++ {
			data[i] ^= mask[i%4]
		}
	}
	return op, data, nil
}
