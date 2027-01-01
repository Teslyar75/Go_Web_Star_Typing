"""Снять материал «Оживи планету» с образца на Python: python scripts/export_planet.py <папка образца>

Пишет internal/planet/a1.json.gz (темы, сюжет, комикс) и internal/planet/testdata/parity.json.gz — ответы с решениями
образца, по которым go test сверяет проверку. Все темы, и «Семья» тоже, приведены к одному виду.
Нужен только для переноса: новые темы пишутся уже в GO.
"""
import gzip
import json
import random
import sys
from pathlib import Path

SRC, OUT = Path(sys.argv[1]).resolve(), Path(__file__).resolve().parents[1] / "internal" / "planet"
sys.path.insert(0, str(SRC))
from stamina import planet_exam as x, planet_family as fam, planet_frames as fr, planet_story as st  # noqa: E402
from stamina.lounge import planet_sheet as sheet  # noqa: E402

UI, TARGET = fam.LANGS, x.TARGET
TR = {u: json.loads((SRC / f"stamina/i18n/{u}.json").read_text(encoding="utf-8")) for u in UI}


def tr(text: str) -> list[str]:
    return [TR[u].get(text, text) for u in UI]


PROMPTS_RU = sheet.prompts()
PROMPTS = {u: {k: TR[u].get(v, v) for k, v in PROMPTS_RU.items()} for u in UI}
assert all(v in TR["ru"] for v in PROMPTS_RU.values()), "подсказки снимать с русским языком программы"


def merge(make) -> list[dict]:
    """Одни и те же задания на всех языках — в одно: make(lang, ui) -> [Task]."""
    grid = {(lang, u): make(lang, u) for lang in TARGET for u in UI}
    out = []
    for n, first in enumerate(grid["en", "ru"]):
        per = {k: v[n] for k, v in grid.items()}
        row = {"kind": first.kind, "thing": first.thing, "lesson": first.lesson, "prompt": [per["en", u].prompt for u in UI]}
        if any(per[lang, u].prompt != per["en", u].prompt for lang in TARGET for u in UI):
            row["prompt"] = [PROMPTS[u]["form"] for u in UI]            # «Заполните поле анкеты «Name»»: поле на изучаемом языке
            row["field"] = [per[lang, "ru"].prompt[len(PROMPTS["ru"]["form"]) + 2:-1] for lang in TARGET]
            for lang in TARGET:
                for i, u in enumerate(UI):
                    assert per[lang, u].prompt == f"{row['prompt'][i]} «{row['field'][TARGET.index(lang)]}»"
        for lang in TARGET:
            assert len({tuple(per[lang, u].answers) for u in UI}) == 1 and len({per[lang, u].line for u in UI}) == 1
            assert not any(c in a for a in per[lang, "ru"].answers for c in "{};")
        row["answers"] = [list(per[lang, "ru"].answers) for lang in TARGET]
        if first.line:
            row["line"] = [per[lang, "ru"].line for lang in TARGET]
        if first.text:
            row["card"] = first.text.removeprefix("card:")
        if first.points:
            row["points"] = [{"label": [per["en", u].points[k][0] for u in UI], "want": [per[lang, "ru"].points[k][1] for lang in TARGET]}
                             for k in range(len(first.points))]
            row["minimum"] = [min([per[lang, "ru"].minimum, *(len(x.plain_words(a)) for a in per[lang, "ru"].answers[:1])]) for lang in TARGET]     # краткий полный ответ не теряет балл
        out.append(row)
    return out


def sevens(v):
    return [v] * 7 if isinstance(v, str) else list(v)


def closed(rows) -> list[dict]:
    return [{"kind": "say", "thing": r["thing"], "lesson": 1, "prompt": [x.show(r[u]) for u in UI], "answers": [x.expand(r[lang]) for lang in TARGET]} for r in rows]


def reading(theme: str, mod, who: str, v: int) -> dict:
    if theme != "family":
        text, claims = mod.READ[v]
        return {"text": list(text), "claims": [[{"true": t, "thing": thing, "claim": list(c)}] for t, thing, c in claims]}
    import re
    other = "martin" if who == "anna" else "anna"
    drop = lambda s: re.sub(r"^(Yes|Ja|Oui|Sí|Sì), (\w)", lambda m: m[2].upper(), s)  # noqa: E731
    text = [x._reading(who, lang, random.Random(1), PROMPTS["ru"])[0].text for lang in TARGET]
    keys = ["age", "from", "city", "job", "family", "like"]
    return {"text": text, "claims": [[{"true": w == who, "thing": fam.CARDS[who]["who"], "claim": [drop(x.show(x._fill(fam.CARDS[w], k, lang))) for lang in TARGET]}
                                      for w in (who, other)] for k in keys]}


def theme_pack(theme: str) -> dict:
    mod, cards, ch = x.THEMES[theme], list(x.THEMES[theme].CARDS), st.CHAPTERS[theme]
    def part(name, v, cut=slice(None)):
        return merge(lambda lang, u: x.paper(name, lang, u, PROMPTS[u], v, theme)[cut])
    if theme == "family":
        names = ("meeting", "office")
        asks = [merge(lambda lang, u, w=w: [x._asking(w, k, lang, u) for k in ("name", "age", "from", "city", "job", "family", "like", "phone")]) for w in reversed(cards)]
        listen = []
    else:
        names = tuple(mod.SCENES)
        asks = [merge(lambda lang, u: [x.Task("say", x._at(mod.ASK[k], u), x.expand(mod.QUESTIONS[k][TARGET.index(lang)]), mod.ASK_THING[k], lesson=2) for k in mod.ASK])] * 2
        listen = [{"thing": t, "line": list(line), "question": sevens(q), "options": [sevens(o) for o in opts]} for t, line, q, opts in mod.LISTEN]
    return {"id": theme, "name": tr(sheet.theme_name(theme)), "heading": tr(sheet.theme_title(theme)), "story": {k: list(ch[k]) for k in ch},
            "cards": {w: {"text": [x.card_text(w, u) for u in UI], "form": [x.card_text(w + ":form", u) for u in UI] if theme != "family" else []} for w in cards},
            "speakers": {p: fr.speaker(theme, p) for p in x.PARTS}, "words": closed(mod.WORDS), "rule": closed(mod.RULE), "listen": listen,
            "interview": [part("interview", v) for v in (0, 1)], "read": [reading(theme, mod, cards[v], v) for v in (0, 1)], "asks": asks,
            "scenes": [merge(lambda lang, u, n=n: x._scene(mod, n, lang, u)) for n in names], "tell": [part("story", v) for v in (0, 1)], "letter": [part("letter", v) for v in (0, 1)]}


def parity(pack: dict) -> dict:
    """Ответы с решениями образца: верные, испорченные, чужие."""
    rnd, rows = random.Random(7), {"same": [], "heard": [], "digits": [], "spell": [], "judge": []}
    pools = {i: [] for i in range(5)}
    for t in pack["themes"]:
        for group in (t["words"], t["rule"], *t["interview"], *t["asks"], *t["scenes"], *t["letter"]):
            for task in group:
                for i in range(5):
                    if task["kind"] == "say":
                        pools[i].append(task["answers"][i])
        for v in (0, 1):
            for task in (*t["tell"][v], *t["letter"][v]):
                if task["kind"] == "open":
                    for i, lang in enumerate(TARGET):
                        want = [(p["label"][5], p["want"][i]) for p in task["points"]]
                        k = x.Task("open", "", points=want, minimum=task["minimum"][i])
                        for text in {task["answers"][i][0] if task["answers"][i] else "", " ".join(rnd.choice(pools[i])[0] for _ in range(6)), "?"}:
                            m = x.judge(k, text)
                            rows["judge"].append([[w for _l, w in want], task["minimum"][i], text, m.points, m.words, m.score()])

    def spoil(s: str) -> str:
        words = s.split()
        kind = rnd.randrange(7)
        if kind == 0 and len(words) > 1:
            words.pop(rnd.randrange(len(words)))
        elif kind == 1:
            n = rnd.randrange(len(words)); w = words[n]; words[n] = w[:-1] or w
        elif kind == 2:
            n = rnd.randrange(len(words)); words[n] = words[n][::-1]
        elif kind == 3:
            words.insert(rnd.randrange(len(words) + 1), rnd.choice(["not", "nicht", "pas", "no", "non", "the", "la", "und"]))
        elif kind == 4 and len(words) > 1:
            n = rnd.randrange(len(words) - 1); words[n:n + 2] = ["".join(words[n:n + 2])]
        elif kind == 5:
            return s.upper().replace("'", "’")
        else:
            return x.fam and " ".join(x.plain_words(s))
        return " ".join(words)
    for i, lang in enumerate(TARGET):
        for answers in pools[i]:
            tries = {rnd.choice(answers), spoil(answers[0]), spoil(rnd.choice(answers)), rnd.choice(rnd.choice(pools[i]))}
            for s in sorted(tries):
                rows["same"].append([lang, answers, s, x.same(answers, s, lang)])
                rows["heard"].append([lang, answers, s, x.quality(answers, s, lang)])
        for s in ("3817", "three eight one seven", "drei acht eins sieben", "trois huit un sept", "de huit un sept", "tres ocho uno siete", "tre otto uno sette", "38 17", "", "eleven"):
            rows["digits"].append([lang, s, x.digits(s, lang)])
    for name in ("Anna", "Martin"):
        for s in ("a n n a", "A, N, N, A.", "anna", "m a r t i n", ""):
            rows["spell"].append([name, s, x.spelled(name, s)])
    return rows


def write(path: Path, data) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    raw = json.dumps(data, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
    path.write_bytes(gzip.compress(raw, 9, mtime=0))
    print(path.name, len(raw) // 1024, "КБ →", path.stat().st_size // 1024, "КБ")


pack = {
    "ui": UI, "target": TARGET, "prologue": list(st.PROLOGUE), "prompts": {k: tr(v) for k, v in PROMPTS_RU.items()}, "parts": {p: tr(sheet.part_name(p)) for p in x.PARTS},
    "names": {t: tr(sheet.theme_name(t)) for t in ("family", "food", "home", "travel", "service", "study", "leisure", "nature", "work", "final")},
    "cast": {who: {"name": [name[2] if u == "uk" else name[1] if u == "ru" else name[0] for u in UI], "about": list(about)} for who, (name, about) in fr.CAST.items()},
    "frames": [{"theme": t, "text": list(text), "page": fr.PAGES[n // fr.PER_PAGE], "box": list(fr.BOXES[n // fr.PER_PAGE][n % fr.PER_PAGE])} for n, (t, text) in enumerate(fr.FRAMES)],
    "themes": [theme_pack(t) for t in x.THEMES],
}
for who in fr.CAST:
    assert pack["cast"][who]["name"] == [st.name(who, u) for u in UI]
write(OUT / "a1.json.gz", pack)
write(OUT / "testdata" / "parity.json.gz", parity(pack))
