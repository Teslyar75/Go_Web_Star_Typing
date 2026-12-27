package termsim

import (
	"sort"
	"strings"
)

var psVerbs = [][2]string{
	{"Get-ChildItem", "Список файлов и папок"},
	{"Get-Content", "Содержимое файла"},
	{"Get-Process", "Процессы"},
	{"Get-Service", "Службы"},
	{"Get-Command", "Какие есть команды"},
	{"Get-Help", "Справка по команде"},
	{"Get-Member", "Свойства и методы объекта"},
	{"Get-Location", "Текущая папка"},
	{"Get-Date", "Дата и время"},
	{"Get-Alias", "Псевдонимы"},
	{"Get-Variable", "Переменные"},
	{"Get-History", "История команд"},
	{"Get-Module", "Модули"},
	{"Get-NetTCPConnection", "Сетевые соединения"},
	{"Set-Location", "Перейти в папку"},
	{"Set-Content", "Записать файл"},
	{"Add-Content", "Дописать в файл"},
	{"New-Item", "Создать файл или папку"},
	{"Remove-Item", "Удалить"},
	{"Copy-Item", "Копировать"},
	{"Move-Item", "Переместить"},
	{"Rename-Item", "Переименовать"},
	{"Test-Path", "Есть ли путь"},
	{"Stop-Process", "Завершить процесс"},
	{"Start-Service", "Запустить службу"},
	{"Stop-Service", "Остановить службу"},
	{"Restart-Service", "Перезапустить службу"},
	{"Set-Service", "Настроить службу"},
	{"Where-Object", "Отобрать объекты"},
	{"Select-Object", "Выбрать свойства или первые N"},
	{"Sort-Object", "Отсортировать"},
	{"Group-Object", "Сгруппировать"},
	{"Measure-Object", "Посчитать"},
	{"ForEach-Object", "Выполнить для каждого"},
	{"Select-String", "Найти текст"},
	{"ConvertTo-Json", "В JSON"},
	{"ConvertFrom-Json", "Из JSON"},
	{"Export-Csv", "В файл CSV"},
	{"Import-Csv", "Из файла CSV"},
	{"Out-File", "Вывод в файл"},
	{"Write-Output", "Вывести"},
	{"Test-NetConnection", "Проверить порт"},
	{"Resolve-DnsName", "Имя в адрес"},
	{"Format-Table", "Показать таблицей"},
	{"Format-List", "Показать списком"},
}

func init() {
	type fn = func(s *PowerShell, c *psCall) []any
	status := func(v string) fn { return func(s *PowerShell, c *psCall) []any { return s.service(c, v) } }
	setVar := func(s *PowerShell, c *psCall) []any {
		s.vars.set(strings.ToLower(textOf(c.arg(0, "name"))), c.arg(1, "value"))
		return nil
	}
	psCmds = map[string]fn{
		"get-process":  func(s *PowerShell, c *psCall) []any { return objs(s.getProcess(c)) },
		"stop-process": (*PowerShell).stopProcess,
		"start-process": func(s *PowerShell, c *psCall) []any {
			_, n := winSplit(textOf(c.arg(0, "filepath")))
			if n = strings.TrimSuffix(n, ".exe"); n == "" {
				n = "app"
			}
			if len(s.procs) > 200 {
				fail("Слишком много процессов")
			}
			id := int64(0)
			for _, x := range s.procs {
				id = max(id, int64(toF(x.m["Id"])))
			}
			s.procs = append(s.procs, obj("Process", "Id", id+4, "ProcessName", n, "CPU", 0.01, "WS", int64(20<<20)))
			return nil
		},
		"get-service": func(s *PowerShell, c *psCall) []any {
			if n := c.arg(0, "name"); truthy(n) {
				return objs(s.pick(s.services, n, "Name", "service"))
			}
			return objs(s.services)
		},
		"start-service": status("Running"), "restart-service": status("Running"), "stop-service": status("Stopped"),
		"set-service": func(s *PowerShell, c *psCall) []any {
			for _, x := range s.pick(s.services, c.arg(0, "name"), "Name", "service") {
				if v, ok := c.p.m["startuptype"]; ok {
					x.set("StartType", capitalize(textOf(v)))
				}
				if v, ok := c.p.m["status"]; ok {
					x.set("Status", capitalize(textOf(v)))
				}
			}
			return nil
		},
		"get-childitem": (*PowerShell).childItem, "get-item": (*PowerShell).childItem, "get-content": (*PowerShell).getContent,
		"set-content": func(s *PowerShell, c *psCall) []any { return s.save(c, false) },
		"add-content": func(s *PowerShell, c *psCall) []any { return s.save(c, true) },
		"out-file": func(s *PowerShell, c *psCall) []any {
			s.write(c.arg(0, "filepath", "path"), s.show(c.d), c.p.has("append"))
			return nil
		},
		"clear-content": func(s *PowerShell, c *psCall) []any {
			for _, f := range s.paths(&psCall{p: c.p, pos: c.pos}) {
				s.files.set(f, sp(""))
			}
			return nil
		},
		"new-item": (*PowerShell).newItem, "remove-item": (*PowerShell).removeItem,
		"copy-item": func(s *PowerShell, c *psCall) []any { return s.transfer(c, false) },
		"move-item": func(s *PowerShell, c *psCall) []any { return s.transfer(c, true) },
		"rename-item": func(s *PowerShell, c *psCall) []any {
			fs := s.paths(c)
			if len(fs) == 0 {
				fail("Не указан параметр -Path")
			}
			up, _ := winSplit(fs[0])
			to := up + `\` + textOf(c.arg(1, "newname"))
			for _, x := range append([]string{fs[0]}, s.kids(fs[0])...) {
				t := s.files.m[x]
				s.files.del(x)
				s.files.set(to+x[len(fs[0]):], t)
			}
			return nil
		},
		"test-path": func(s *PowerShell, c *psCall) []any {
			ok := false
			if e := catch(func() { ok = len(s.expand(c.arg(0, "path"))) > 0 }); e != nil {
				ok = false
			}
			return []any{ok}
		},
		"get-location": func(s *PowerShell, _ *psCall) []any { return []any{obj("Path", "Path", s.cwd)} },
		"set-location": func(s *PowerShell, c *psCall) []any {
			full := s.needPath(c.argOr("~", "path"))
			if s.files.m[full] != nil {
				fail("'", full, "' — это файл, а не папка.")
			}
			s.cwd = full
			return nil
		},
		"join-path": func(_ *PowerShell, c *psCall) []any {
			return []any{strings.TrimRight(textOf(c.arg(0, "path")), `\`) + `\` + textOf(c.arg(1, "childpath"))}
		},
		"where-object": func(s *PowerShell, c *psCall) []any {
			b, ok := c.arg(0, "filterscript").(psBlock)
			if !ok {
				fail("Where-Object ждёт { $_.Свойство -eq значение }")
			}
			var out []any
			for _, x := range c.d {
				if truthy(unwrap(s.callBlock(b, x))) {
					out = append(out, x)
				}
			}
			return out
		},
		"foreach-object": func(s *PowerShell, c *psCall) []any {
			a := c.arg(0, "process", "membername")
			b, isBlock := a.(psBlock)
			var out []any
			for _, x := range c.d {
				if isBlock {
					out = append(out, s.callBlock(b, x)...)
				} else if v := getProp(x, textOf(a)); v != nil {
					out = append(out, v)
				}
				psSized(out)
			}
			return out
		},
		"select-object": (*PowerShell).selectObject, "sort-object": (*PowerShell).sortObject,
		"group-object": func(s *PowerShell, c *psCall) []any {
			spec := c.arg(0, "property")
			g := newMap[[]any]()
			for _, x := range c.d {
				v := x
				if spec != nil {
					_, v = s.calc(spec, x)
				}
				g.set(textOf(v), append(g.m[textOf(v)], x))
			}
			var out []any
			for _, k := range g.keys {
				out = append(out, obj("Group", "Count", int64(len(g.m[k])), "Name", k, "Group", g.m[k]))
			}
			return out
		},
		"measure-object": (*PowerShell).measure, "select-string": (*PowerShell).selectString,
		"convertto-json": func(_ *PowerShell, c *psCall) []any {
			if len(c.d) == 1 {
				return []any{toJSONText(c.d[0], "")}
			}
			return []any{toJSONText(append([]any{}, c.d...), "")}
		},
		"convertfrom-json": func(_ *PowerShell, c *psCall) []any {
			d := c.d
			if len(d) == 0 {
				d = psList(c.arg(0, "inputobject"))
			}
			parts := make([]string, len(d))
			for i, x := range d {
				parts[i] = textOf(x)
			}
			return psList(fromJSONText(strings.Join(parts, "\n")))
		},
		"convertto-csv": func(_ *PowerShell, c *psCall) []any { return strs(lines(csvText(c.d))) },
		"export-csv": func(s *PowerShell, c *psCall) []any {
			s.write(c.arg(0, "path"), csvText(c.d), c.p.has("append"))
			return nil
		},
		"import-csv": func(s *PowerShell, c *psCall) []any {
			var out []any
			for _, f := range s.paths(c) {
				if t := s.files.m[f]; t != nil {
					out = append(out, fromCSV(*t)...)
				}
			}
			return out
		},
		"convertfrom-csv": func(_ *PowerShell, c *psCall) []any {
			parts := make([]string, len(c.d))
			for i, x := range c.d {
				parts[i] = textOf(x)
			}
			return fromCSV(strings.Join(parts, "\n"))
		},
		"format-table": func(s *PowerShell, c *psCall) []any { return s.format(c, false) },
		"format-list":  func(s *PowerShell, c *psCall) []any { return s.format(c, true) },
		"out-string":   func(s *PowerShell, c *psCall) []any { return []any{s.show(c.d)} },
		"out-null":     func(*PowerShell, *psCall) []any { return nil },
		"clear-host":   func(*PowerShell, *psCall) []any { return nil },
		"write-output": func(_ *PowerShell, c *psCall) []any {
			var out []any
			for _, x := range c.pos {
				out = append(out, psList(x)...)
			}
			if len(out) == 0 {
				return c.d
			}
			return out
		},
		"write-host": func(_ *PowerShell, c *psCall) []any { return []any{textOf(append([]any{}, c.pos...))} },
		"get-command": func(_ *PowerShell, c *psCall) []any {
			name := textOf(c.argOr("*", "name"))
			if v, ok := c.p.m["noun"]; ok {
				name = "*-" + textOf(v)
			}
			if v, ok := c.p.m["verb"]; ok {
				name = textOf(v) + "-*"
			}
			var hit [][2]string
			for _, v := range psVerbs {
				if fnmatch(v[0], name, true) {
					hit = append(hit, v)
				}
			}
			if len(hit) == 0 {
				fail("The term '", name, "' is not recognized as a name of a cmdlet.")
			}
			sort.Slice(hit, func(i, j int) bool { return hit[i][0] < hit[j][0] })
			var out []any
			for _, v := range hit {
				out = append(out, obj("Command", "CommandType", "Cmdlet", "Name", v[0], "Definition", v[1]))
			}
			return out
		},
		"get-help": func(_ *PowerShell, c *psCall) []any {
			name := strings.ToLower(textOf(c.argOr("Get-Help", "name")))
			if a, ok := psAliases[name]; ok {
				name = a
			}
			for _, v := range psVerbs {
				if strings.ToLower(v[0]) == name {
					return []any{"NAME\n    " + v[0] + "\n\nSYNOPSIS\n    " + v[1] + ".\n\nПримеры и параметры — в учебнике (F2)."}
				}
			}
			fail("Справки по этой команде нет. Список: Get-Command")
			return nil
		},
		"get-member": func(_ *PowerShell, c *psCall) []any {
			if len(c.d) == 0 {
				fail("You must specify an object for the Get-Member cmdlet. Подай объект через конвейер.")
			}
			var out []any
			if o, ok := c.d[0].(*psObj); ok {
				ks := append([]string{}, o.keys...)
				sort.Strings(ks)
				for _, k := range ks {
					t := "object"
					switch o.m[k].(type) {
					case string:
						t = "string"
					case float64:
						t = "double"
					case int64:
						t = "int"
					case bool:
						t = "bool"
					}
					out = append(out, obj("Member", "Name", k, "MemberType", "Property", "Definition", t))
				}
				return out
			}
			for _, n := range strings.Fields("Contains Length Replace Split Substring ToLower ToUpper Trim") {
				out = append(out, obj("Member", "Name", n, "MemberType", iif(n == "Length", "Property", "Method"), "Definition", "string"))
			}
			return out
		},
		"get-alias": func(_ *PowerShell, c *psCall) []any {
			name := textOf(c.argOr("*", "name"))
			var ks []string
			for k := range psAliases {
				if fnmatch(k, name, true) {
					ks = append(ks, k)
				}
			}
			sort.Strings(ks)
			var out []any
			for _, k := range ks {
				d := psAliases[k]
				for _, v := range psVerbs {
					if strings.EqualFold(v[0], d) {
						d = v[0]
					}
				}
				out = append(out, obj("Alias", "Name", k, "Definition", d))
			}
			return out
		},
		"get-variable": func(s *PowerShell, c *psCall) []any {
			name := textOf(c.argOr("*", "name"))
			var out []any
			for _, k := range s.vars.keys {
				if !has([]string{"true", "false", "null", "_"}, k) && fnmatch(k, name, true) {
					out = append(out, obj("Variable", "Name", k, "Value", textOf(s.vars.m[k])))
				}
			}
			return out
		},
		"set-variable": setVar, "new-variable": setVar,
		"get-history": func(s *PowerShell, _ *psCall) []any {
			var out []any
			for i, x := range s.Calls[max(0, len(s.Calls)-30):] {
				out = append(out, obj("History", "Id", int64(i+1), "CommandLine", x))
			}
			return out
		},
		"get-date": func(_ *PowerShell, c *psCall) []any {
			if f, ok := c.p.m["format"]; ok {
				t := textOf(f)
				for _, r := range [][2]string{{"yyyy", "2026"}, {"MM", "11"}, {"dd", "21"}, {"HH", "10"}, {"mm", "01"}, {"ss", "12"}} {
					t = strings.ReplaceAll(t, r[0], r[1])
				}
				return []any{t}
			}
			return []any{"Saturday, 21 November 2026 10:01:12"}
		},
		"test-netconnection": func(_ *PowerShell, c *psCall) []any {
			host := textOf(c.argOr("localhost", "computername"))
			o := obj("Net", "ComputerName", host, "RemoteAddress", iif(host == "localhost", "127.0.0.1", "10.0.0.5"))
			port, ok := c.p.m["port"]
			if !ok {
				o.set("PingSucceeded", true)
				return []any{o}
			}
			n := toI(port)
			o.set("RemotePort", port)
			o.set("TcpTestSucceeded", n == 8080 || n == 22 || n == 443 || n == 9000)
			return []any{o}
		},
		"get-nettcpconnection": func(_ *PowerShell, c *psCall) []any {
			var out []any
			for _, r := range []struct {
				port int64
				st   string
				pid  int64
			}{{8080, "Listen", 3100}, {22, "Listen", 5678}, {9000, "Listen", 2048}, {50112, "Established", 4200}} {
				if v, ok := c.p.m["localport"]; ok {
					hit := false
					for _, x := range psList(v) {
						hit = hit || toF(number(x)) == float64(r.port)
					}
					if !hit {
						continue
					}
				}
				if v, ok := c.p.m["state"]; ok && !psCmp("eq", r.st, v) {
					continue
				}
				out = append(out, obj("Tcp", "LocalAddress", "0.0.0.0", "LocalPort", r.port, "State", r.st, "OwningProcess", r.pid))
			}
			if len(out) == 0 {
				fail("No matching MSFT_NetTCPConnection objects found.")
			}
			return out
		},
	}
}
