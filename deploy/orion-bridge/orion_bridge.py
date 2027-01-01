#!/usr/bin/env python3
"""Мост Ориона: отвечает первая живая модель из цепочки FreeLLMAPI -> OpenRouter -> OpenCode.

GET  /health -> {ok, cli, model, port, chain}
POST /chat   {prompt, model} -> {reply, backend, model, error}     (/run — то же)

Слушает только 127.0.0.1:4096 — этот адрес ядро берёт по умолчанию (ORION_OPENCODE_URL).
Ключи: ~/.config/orion-ai/keys.json, {"freellmapi": "...", "openrouter": "..."}; в журнал и ответы не попадают.
Нет ключа или программы — звено пропускается. Нужен Python 3.10+, пакеты не нужны.
"""
import json
import os
import shutil
import subprocess
import threading
import time
import urllib.error
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

PORT = int(os.environ.get("ORION_BRIDGE_PORT", "4096"))
KEYS_FILE = Path(os.environ.get("ORION_BRIDGE_KEYS", Path.home() / ".config/orion-ai/keys.json"))
WORK = Path.home() / ".local/state/orion-bridge-opencode"
FREE_URL, FREE_MODEL = "http://127.0.0.1:31415/v1", "gemini-3.5-flash-lite"
OR_URL, OR_MODEL = "https://openrouter.ai/api/v1", "openrouter/free"
OC_MODEL = os.environ.get("ORION_OPENCODE_FALLBACK_MODEL", "opencode/big-pickle")
BUDGET = 55.0      # секунд на весь ответ: ядро ждёт 60
PAUSE = 60.0       # столько секунд не начинаем с модели, которая только что не ответила
MAX_BODY = 2_000_000
SYSTEM = ("Ты — Орион, бортовой искусственный интеллект проекта Star Typing. "
          "Отвечай на языке пользователя, дружелюбно, кратко и по делу. Отвечай только текстом.")
# Вопрос приходит с сайта, поэтому у OpenCode здесь нет никаких инструментов.
# Запрет общий, а не списком: в OpenCode 2 есть и автоматизации, которые умеют запускать команды.
AGENT = ('---\ndescription: Орион, только беседа\nmode: primary\n'
         'permission:\n  "*": deny\n---\n\n') + SYSTEM + "\n"


def keys():
    try:
        return json.loads(KEYS_FILE.read_text(encoding="utf-8"))
    except (OSError, ValueError):
        return {}


def chat(url, key, model, prompt, timeout):
    if not key:
        raise LookupError("no_key")
    body = {"model": model, "messages": [{"role": "system", "content": SYSTEM}, {"role": "user", "content": prompt}]}
    req = urllib.request.Request(url + "/chat/completions", json.dumps(body).encode(), {
        "Content-Type": "application/json", "Authorization": "Bearer " + key})
    with urllib.request.urlopen(req, timeout=timeout) as r:
        d = json.load(r)
    text = (d.get("choices") or [{}])[0].get("message", {}).get("content") or ""
    if isinstance(text, list):
        text = "".join(p.get("text", "") for p in text if isinstance(p, dict))
    return text.strip(), d.get("model") or model


def ask_free(prompt, model, timeout):
    name = model.removeprefix("freellmapi/") if model.startswith("freellmapi/") else FREE_MODEL
    return chat(FREE_URL, keys().get("freellmapi"), name, prompt, timeout)


def ask_openrouter(prompt, model, timeout):
    return chat(OR_URL, keys().get("openrouter"), OR_MODEL, prompt, timeout)


def ask_opencode(prompt, model, timeout):
    exe = shutil.which("opencode")
    if not exe:
        raise LookupError("no_cli")
    model = model if model.startswith("opencode/") else OC_MODEL
    agent = WORK / ".opencode/agents/orion-bridge.md"
    if not agent.exists() or agent.read_text(encoding="utf-8") != AGENT:
        agent.parent.mkdir(parents=True, exist_ok=True)
        agent.write_text(AGENT, encoding="utf-8")
    p = subprocess.run([exe, "run", "--format", "json", "--agent", "orion-bridge", "--model", model, "Вопрос пилота: " + prompt],
                       stdin=subprocess.DEVNULL, capture_output=True, timeout=timeout, cwd=WORK)
    text, error = "", f"exit_{p.returncode}"
    for line in p.stdout.decode("utf-8", "replace").splitlines():
        try:
            ev = json.loads(line)
        except ValueError:
            continue
        if not isinstance(ev, dict):
            continue
        if ev.get("type") == "text":
            text += str((ev.get("part") or {}).get("text") or "")
        elif ev.get("type") == "error" and isinstance(ev.get("error"), dict):
            error = str(ev["error"].get("type") or error)   # например, provider.free-limit
    if not text.strip():
        raise RuntimeError(error)
    return text.strip(), model


CHAIN = {"freellmapi": (ask_free, 25.0), "openrouter": (ask_openrouter, 18.0), "opencode": (ask_opencode, 30.0)}
_failed = {}       # звено -> когда не ответило
_lock = threading.Lock()


def order(model):
    """Звенья по порядку. Выбранная модель OpenCode идёт первой, недавно молчавшие — последними."""
    names = sorted(CHAIN, key=lambda n: not (n == "opencode" and model.startswith("opencode/")))
    with _lock:
        now = time.monotonic()
        return sorted(names, key=lambda n: n in _failed and now - _failed[n] < PAUSE)


def reason(e):
    """Короткая причина без текста ответа сервиса: в нём могут быть личные данные."""
    if isinstance(e, urllib.error.HTTPError):
        return f"http_{e.code}"
    return str(e) if isinstance(e, (LookupError, RuntimeError)) else type(e).__name__


def answer(prompt, model=""):
    start, errors = time.monotonic(), []
    for name in order(model):
        ask, limit = CHAIN[name]
        left = BUDGET - (time.monotonic() - start)
        if left < 5:
            break
        try:
            reply, used = ask(prompt, model, min(limit, left))
            if not reply:
                raise RuntimeError("empty")
        except Exception as e:  # noqa: BLE001 — любая поломка звена значит «спросить следующее»
            errors.append(f"{name}:{reason(e)}")
            with _lock:
                _failed[name] = time.monotonic()
            continue
        with _lock:
            _failed.pop(name, None)
        print(f"ok {name} {used} {time.monotonic() - start:.1f}s", *errors, flush=True)
        return {"reply": reply, "backend": name, "model": used, "error": ""}
    print("fail", *errors, flush=True)
    return {"reply": "", "error": "all_backends_failed", "detail": "; ".join(errors)}


class Handler(BaseHTTPRequestHandler):
    timeout = 30

    def log_message(self, *args):
        pass

    def reply(self, code, obj):
        raw = json.dumps(obj, ensure_ascii=False).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def local(self):
        """Чужая страница в браузере не должна тратить лимиты: ей не подделать Host и тип JSON без разрешения."""
        return self.headers.get("Host", "").rsplit(":", 1)[0] in ("127.0.0.1", "localhost")

    def do_GET(self):
        if not self.local() or self.path.split("?")[0] != "/health":
            return self.reply(404, {"error": "not_found"})
        # cli — признак готовности для ядра: годится любое звено, не только OpenCode
        k = keys()
        ready = [n for n in CHAIN if (shutil.which("opencode") if n == "opencode" else k.get(n))]
        self.reply(200, {"ok": True, "cli": shutil.which("opencode") or ("bridge" if ready else ""),
                         "model": "freellmapi/" + FREE_MODEL, "port": PORT, "chain": ready})

    def do_POST(self):
        if not self.local() or self.path.split("?")[0] not in ("/chat", "/run"):
            return self.reply(404, {"error": "not_found"})
        if self.headers.get_content_type() != "application/json":
            return self.reply(415, {"error": "json_only"})
        try:
            size = int(self.headers.get("Content-Length") or 0)
            if not 0 < size <= MAX_BODY:
                return self.reply(413, {"error": "bad_size"})
            body = json.loads(self.rfile.read(size))
            prompt, model = str(body.get("prompt") or "").strip(), str(body.get("model") or "").strip()
        except (ValueError, AttributeError):
            return self.reply(400, {"error": "bad_json"})
        if not prompt:
            return self.reply(400, {"error": "empty"})
        res = answer(prompt, model)
        self.reply(502 if res["error"] else 200, res)


if __name__ == "__main__":
    print(f"Мост Ориона: http://127.0.0.1:{PORT}", flush=True)
    ThreadingHTTPServer(("127.0.0.1", PORT), Handler).serve_forever()
