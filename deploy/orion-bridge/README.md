# Мост Ориона

Орион на своём компьютере отвечает через первую живую модель: **FreeLLMAPI → OpenRouter → OpenCode**.
Не ответила одна — вопрос уходит следующей, а молчавшая минуту стоит в конце очереди.
Ядро находит мост само: `http://127.0.0.1:4096`, другой адрес задаёт `ORION_OPENCODE_URL`.

Достаточно любого одного звена:

- **FreeLLMAPI** — программа запущена на порту 31415, её ключ записан в файл ключей;
- **OpenRouter** — ключ в том же файле;
- **OpenCode** — команда `opencode`, ключ не нужен.

Бесплатные сервисы могут хранить сообщения: личное туда не пишите.

## Установка на Linux

Из этой папки:

```bash
install -Dm755 orion_bridge.py ~/.local/share/orion-bridge/orion_bridge.py
install -Dm644 orion-bridge.service ~/.config/systemd/user/orion-bridge.service
systemctl --user daemon-reload && systemctl --user enable --now orion-bridge
```

Ключи — в `~/.config/orion-ai/keys.json`, закройте его от других: `chmod 600`.

```json
{"freellmapi": "ключ", "openrouter": "ключ"}
```

Проверка: `curl http://127.0.0.1:4096/health`, журнал: `journalctl --user -u orion-bridge`.
Тесты: `python3 -m unittest discover deploy/orion-bridge` из корня проекта.
