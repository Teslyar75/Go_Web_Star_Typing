package term

// FileContents отдаёт начальные файлы учебной машины копией.
func FileContents() map[string][]string {
	out := make(map[string][]string, len(fileContents))
	for k, v := range fileContents {
		out[k] = append([]string(nil), v...)
	}
	return out
}

// Legacy отвечает готовым текстом на команды без состояния: сеть, пакеты, редакторы, справка.
func (ft *FakeTerminal) Legacy(head string, args []string, cmd, cwd string, env map[string]string) string {
	ft.Cwd, ft.Env = cwd, env
	return ft.linux(head, args, cmd)
}

// LegacyPS отвечает готовым текстом на командлеты без состояния.
func (ft *FakeTerminal) LegacyPS(name string, args []string, cwd string) string {
	ft.Cwd = cwd
	return ft.powershell(name, args)
}
