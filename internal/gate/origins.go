package gate

import (
	"os"
	"strings"
)

// Страница установки приложений: https://github.com/Teslyar75/My_Lab_Star_GO
const appPage = "https://teslyar75.github.io"

// Origins — чьим страницам отвечать: список через запятую, иначе APP_ORIGINS, иначе наша страница. «-» — никому.
func Origins(list string) (out []string) {
	if list == "" {
		list = os.Getenv("APP_ORIGINS")
	}
	if list == "" {
		list = appPage
	}
	for _, o := range strings.Split(list, ",") {
		if o = strings.TrimRight(strings.TrimSpace(o), "/"); strings.HasPrefix(o, "http") {
			out = append(out, o)
		}
	}
	return out
}
