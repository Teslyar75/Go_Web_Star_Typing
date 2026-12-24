package gate

import (
	"encoding/json"
	"net/http"
)

var full = map[string]string{
	"ru": "Место закончилось. Удалите ненужные книги, документы или фото.",
	"uk": "Місце закінчилося. Видаліть непотрібні книги, документи або фото.",
	"en": "Your storage is full. Delete books, documents or photos you no longer need.",
	"de": "Ihr Speicherplatz ist voll. Löschen Sie nicht mehr benötigte Bücher, Dokumente oder Fotos.",
	"fr": "Votre espace est plein. Supprimez les livres, documents ou photos inutiles.",
	"es": "No queda espacio. Elimine libros, documentos o fotos que no necesite.",
	"it": "Lo spazio è esaurito. Elimini libri, documenti o foto che non servono.",
}

// quotaText — на языке интерфейса: сайт называет его cookie, мобильный модуль — заголовком.
func quotaText(r *http.Request) string {
	lang := r.Header.Get("X-UI-Lang")
	if c, err := r.Cookie("st_ui_lang"); lang == "" && err == nil {
		lang = c.Value
	}
	text, ok := full[lang]
	if !ok {
		text = full["en"]
	}
	b, _ := json.Marshal(text)
	return string(b)
}
