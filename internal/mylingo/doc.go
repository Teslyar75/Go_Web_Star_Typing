// Package mylingo — точки стыковки мобильного модуля MyLingoStar с ядром Star Typing.
//
// Модуль (эталон https://github.com/Teslyar75/New_MyLingoStar, Go-цель
// https://github.com/Teslyar75/GO_New_MyLingoStar-) использует тот же JWT и /api,
// что веб и десктоп. В полном приложении он встроен в отсек «Иностранные языки»
// и может раздаваться отдельно через APPS=… в startyping.env.
//
// Stage 1 не переносит языковые маршруты: они остаются в Python или отвечают 501
// в PURE_GO. Сюда позже войдут клиентские контракты языков/журнала без дублирования
// internal/api (пилоты) и internal/authjwt.
package mylingo

// PrefixedAPI — префиксы, которые модуль вызывает сегодня (эталон Wed/New_MyLingoStar).
// Нужны Stage 3+ на чистом Go; до этого gate проксирует или отдаёт not_migrated.
var PrefixedAPI = []string{
	"/api/pilots",  // уже Go (Stage 1)
	"/api/journal", // Stage 2
	"/api/languages",
	"/api/v1",
}
