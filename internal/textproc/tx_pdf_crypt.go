package textproc

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rc4"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"errors"
)

// Расшифровка PDF с пустым паролем пользователя.

type pdfCrypt struct {
	key      []byte
	stm, str string // rc4, aes, aes256, ""
}

var errPDFPassword = errors.New("PDF защищён паролем")

var pdfPad = []byte{0x28, 0xBF, 0x4E, 0x5E, 0x4E, 0x75, 0x8A, 0x41, 0x64, 0x00, 0x4E, 0x56, 0xFF, 0xFA, 0x01, 0x08,
	0x2E, 0x2E, 0x00, 0xB6, 0xD0, 0x68, 0x3E, 0x80, 0x2F, 0x0C, 0xA9, 0xFE, 0x64, 0x53, 0x69, 0x7A}

func pdfRC4(key, b []byte) []byte {
	c, err := rc4.NewCipher(key)
	if err != nil {
		return b
	}
	out := make([]byte, len(b))
	c.XORKeyStream(out, b)
	return out
}

func (d *pdfDoc) newCrypt(enc any) (*pdfCrypt, error) {
	e := d.dict(enc)
	if e == nil || d.name(e["Filter"]) != "Standard" {
		return nil, errPDFPassword
	}
	str := func(k pdfName) []byte { s, _ := d.get(e[k]).(pdfStr); return s }
	v, r := d.int(e["V"]), d.int(e["R"])
	o, u := str("O"), str("U")
	c := &pdfCrypt{stm: "rc4", str: "rc4"}
	meta := true
	if b, ok := d.get(e["EncryptMetadata"]).(bool); ok {
		meta = b
	}
	if v >= 4 {
		cf := d.dict(e["CF"])
		method := func(k pdfName) string {
			n := d.name(e[k])
			if n == "" || n == "Identity" {
				return ""
			}
			switch d.name(d.dict(cf[n])["CFM"]) {
			case "AESV2":
				return "aes"
			case "AESV3":
				return "aes256"
			case "V2":
				return "rc4"
			}
			return ""
		}
		c.stm, c.str = method("StmF"), method("StrF")
	}
	if r >= 5 {
		ue := str("UE")
		if len(u) < 48 || len(ue) < 32 {
			return nil, errPDFPassword
		}
		hash := func(salt []byte) []byte {
			if r == 5 {
				h := sha256.Sum256(salt)
				return h[:]
			}
			return pdfHash6(salt)
		}
		if !bytes.Equal(hash(u[32:40]), u[:32]) {
			return nil, errPDFPassword
		}
		blk, _ := aes.NewCipher(hash(u[40:48]))
		c.key = make([]byte, 32)
		cipher.NewCBCDecrypter(blk, make([]byte, 16)).CryptBlocks(c.key, ue[:32])
		return c, nil
	}
	if len(o) < 32 || len(u) < 16 {
		return nil, errPDFPassword
	}
	n := 5
	if r >= 3 {
		n = d.int(e["Length"]) / 8
		if v == 4 || n < 5 || n > 16 {
			n = 16
		}
	}
	var id []byte
	if ids := d.arr(d.trailer["ID"]); len(ids) > 0 {
		id, _ = d.get(ids[0]).(pdfStr)
	}
	h := md5.New()
	h.Write(pdfPad)
	h.Write(o[:32])
	var p [4]byte
	binary.LittleEndian.PutUint32(p[:], uint32(int32(d.int(e["P"]))))
	h.Write(p[:])
	h.Write(id)
	if r >= 4 && !meta {
		h.Write([]byte{0xff, 0xff, 0xff, 0xff})
	}
	key := h.Sum(nil)
	if r >= 3 {
		for i := 0; i < 50; i++ {
			s := md5.Sum(key[:n])
			key = s[:]
		}
	}
	c.key = key[:n]
	if r == 2 {
		if len(u) < 32 || !bytes.Equal(pdfRC4(c.key, pdfPad), u[:32]) {
			return nil, errPDFPassword
		}
		return c, nil
	}
	h = md5.New()
	h.Write(pdfPad)
	h.Write(id)
	x := pdfRC4(c.key, h.Sum(nil))
	for i := 1; i <= 19; i++ {
		k := make([]byte, n)
		for j := range k {
			k[j] = c.key[j] ^ byte(i)
		}
		x = pdfRC4(k, x)
	}
	if !bytes.Equal(x, u[:16]) {
		return nil, errPDFPassword
	}
	return c, nil
}

func pdfHash6(salt []byte) []byte {
	s := sha256.Sum256(salt)
	k := s[:]
	for i := 0; ; i++ {
		k1 := bytes.Repeat(k, 64)
		blk, _ := aes.NewCipher(k[:16])
		e := make([]byte, len(k1))
		cipher.NewCBCEncrypter(blk, k[16:32]).CryptBlocks(e, k1)
		sum := 0
		for _, b := range e[:16] {
			sum += int(b)
		}
		switch sum % 3 {
		case 0:
			h := sha256.Sum256(e)
			k = h[:]
		case 1:
			h := sha512.Sum384(e)
			k = h[:]
		default:
			h := sha512.Sum512(e)
			k = h[:]
		}
		if i >= 63 && int(e[len(e)-1]) <= i+1-32 {
			break
		}
	}
	return k[:32]
}

func (c *pdfCrypt) decrypt(b []byte, ref pdfRef, isStr bool) []byte {
	m := c.stm
	if isStr {
		m = c.str
	}
	if m == "" {
		return b
	}
	key := c.key
	if m != "aes256" {
		buf := append([]byte(nil), key...)
		buf = append(buf, byte(ref.n), byte(ref.n>>8), byte(ref.n>>16), byte(ref.g), byte(ref.g>>8))
		if m == "aes" {
			buf = append(buf, 's', 'A', 'l', 'T')
		}
		s := md5.Sum(buf)
		key = s[:min(len(key)+5, 16)]
	}
	if m == "rc4" {
		return pdfRC4(key, b)
	}
	if len(b) < 32 {
		return nil
	}
	blk, err := aes.NewCipher(key)
	if err != nil {
		return b
	}
	body := b[16:]
	body = body[:len(body)/16*16]
	out := make([]byte, len(body))
	cipher.NewCBCDecrypter(blk, b[:16]).CryptBlocks(out, body)
	if pad := int(out[len(out)-1]); pad >= 1 && pad <= 16 && pad <= len(out) {
		out = out[:len(out)-pad]
	}
	return out
}

func (c *pdfCrypt) walk(v any, ref pdfRef) any {
	switch x := v.(type) {
	case pdfStr:
		return pdfStr(c.decrypt(x, ref, true))
	case pdfArr:
		for i := range x {
			x[i] = c.walk(x[i], ref)
		}
	case pdfDict:
		for k, e := range x {
			x[k] = c.walk(e, ref)
		}
	case *pdfStream:
		if x.d["Type"] != pdfName("XRef") {
			c.walk(x.d, ref)
		}
	}
	return v
}
