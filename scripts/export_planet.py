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


HEADING = ["Topic 10 of 10: mock exam", "Thema 10 von 10: Probeprüfung", "Thème 10 sur 10 : l'examen blanc", "Tema 10 de 10: examen de prueba", "Tema 10 di 10: esame di prova", "Тема 10 из 10: пробный экзамен", "Тема 10 з 10: пробний іспит"]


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
                        for text in sorted({task["answers"][i][0] if task["answers"][i] else "", " ".join(rnd.choice(pools[i])[0] for _ in range(6)), "?"}):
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
        for s in ("3817", "three eight one seven", "drei acht eins sieben", "trois huit un sept", "de huit un sept", "tres ocho uno siete", "tre otto uno sette", "38 17", "", "eleven", "five to for", "too de for"):
            rows["digits"].append([lang, s, x.digits(s, lang)])
    for name in ("Anna", "Martin"):
        for s in ("a n n a", "A, N, N, A.", "anna", "m a r t i n", ""):
            rows["spell"].append([name, s, x.spelled(name, s)])
    return rows


def sectors() -> dict:
    """Приказы терраформеру: кусочки фраз, из которых складывается любой приказ и доклад."""
    from stamina import planet_lessons as pl, planet_phrases as pp, planet_scene as ps, planet_valley as pv
    from stamina.lounge import planet_capsule as cap

    def lex(t: str) -> dict:
        do = [f"{pp._VERB[u][pp.VERB_OF[t]]} {pp._what(t, u)}" for u in UI]
        other = "stone" if t != "stone" else "tree"
        gap = []
        for lang in TARGET:
            one = pp.frame(t, lang, 1)
            gap.append(one[0].lower() + one[1:-1])
            assert pp.frame(t, lang, 2, other).endswith(gap[-1] + "."), (t, lang)
        return {"words": [list(pv.answers(t, lang)) for lang in TARGET], "name": [pv.word(t, u) for u in UI], "do": do, "gap": gap, "go": [pp._go(t, u) for u in UI],
                "what": [pp._what(t, u) for u in UI], "the": [pp._the(t, u) for u in UI], "near": [pp._near(t, u) for u in UI]}
    return {"things": {t: lex(t) for t in pv.THINGS}, "sky": list(pv.SKY), "themes": [{"id": k, "name": tr(cap.theme_name(k)), "things": list(v)} for k, v in pv.THEMES.items()],
            "and": [pp._AND[u] for u in UI], "back": [pp._BACK[u] for u in UI], "see": [pp._SEE[u] for u in UI], "green": [pp._GREEN[u] for u in UI],
            "same": [[list(p) for p in pp._SAME[lang]] for lang in TARGET], "spoken": [sorted(pp.spoken(lang)) for lang in TARGET],
            "lessons": [[pl.LESSONS[lang][n][1] for n in (1, 2, 3)] for lang in TARGET], "ground": [list(c) for c in ps.GROUND], "sky_spots": len(ps.SKY), "home": list(ps.HOME), "lake": list(ps.LAKE)}


def sector_parity() -> dict:
    """Фразы и решения образца: приказы всех ступеней, набранное, услышанное и целые контрольные."""
    from types import SimpleNamespace as NS
    from stamina import planet_phrases as pp, planet_scene as ps, planet_valley as pv
    from stamina.lounge.planet_capsule import Capsule
    rnd, rows, things = random.Random(11), {"sentence": [], "order": [], "heard": [], "flight": []}, list(pv.THINGS)
    noise = ["the", "no", "un", "la", "und", "hond", "tri", "please", "max"]

    def spoil(s: str) -> str:
        w, k = s.rstrip(".").split(), rnd.randrange(7)
        n = rnd.randrange(len(w))
        if k == 0 and len(w) > 1:
            w.pop(n)
        elif k == 1:
            w[n] = w[n][:-1] or w[n]
        elif k == 2:
            w.insert(n, rnd.choice(noise))
        elif k == 3:
            w[n] = rnd.choice(pv.answers(rnd.choice(things), "en"))
        elif k == 4:
            return "Max, " + s
        elif k == 5:
            return " ".join(pp.plain_words(s))
        else:
            for a, b in pp._SAME[lang]:
                if b.strip() in s.lower():
                    return s.lower().replace(b.strip(), a.strip(), 1)
        return " ".join(w)
    for lang in TARGET:
        for t in things:
            for level in (1, 2, 3):
                anchor = rnd.choice([x for x in things if x != t and x not in pv.SKY])
                full = pp.sentence(t, lang, level, anchor)
                rows["sentence"].append([t, lang, level, anchor, full, pp.sentence(t, "ru", level, anchor), pp.frame(t, lang, level, anchor)])
                for said in sorted({full, spoil(full), spoil(full), pp.sentence(rnd.choice(things), lang, level, anchor), pv.word(t, lang)}):
                    got = []
                    plan = rnd.randint(1, level)
                    f = NS(over=False, built=False, thing=t, told=0)
                    me = NS(flight=f, lang=lang, level_now=plan, report=[], msg="", color="", anchor=lambda a=anchor: a, game=NS(name="Max", redraw=lambda: None),
                            phrase=lambda n=None, t=t, a=anchor, p=plan: pp.sentence(t, lang, n or p, a), _answered=lambda lv, why, q=0, said="", said_by="": got.append((lv, q)))
                    me._named = lambda w, h, me=me: Capsule._named(me, w, h)
                    Capsule.submit(me, said)
                    rows["order"].append([t, lang, plan, anchor, said, got[0][0] if got else -1])      # -1 — слово верное, но это не приказ
                    got.clear()
                    Capsule.heard(me, [said])
                    rows["heard"].append([t, lang, plan, anchor, said, *got[0]])
    for theme, own in pv.THEMES.items():          # где что встанет и о чём доклад
        for _ in range(12):
            queue = rnd.sample(own, len(own))
            me = NS(flight=pv.Flight(queue), places={}, pos=tuple(map(float, ps.HOME)), report=[])
            levels, places = [], []
            for t in queue:
                level = rnd.randint(me.flight.level, 3)
                anchor = Capsule.anchor(me)
                me.flight.answer(True, level)
                place = Capsule.slot(me, t, level, anchor)
                me.places[t] = place
                goal = ps.GROUND[place] if t not in pv.SKY else (ps.GROUND[me.places[anchor]] if anchor in me.places else ps.LAKE) if level > 1 else None
                stop = (round(me.pos[0]), round(me.pos[1])) if goal is None else (min(ps.N - 2, goal[0] + 2), max(1, goal[1] - 1))
                me.pos = tuple(map(float, ps.HOME if level >= 3 and stop != ps.HOME else stop))
                levels.append(level)
                places.append([place, *stop])
            Capsule._make_report(me)
            rows["flight"].append([queue, levels, places, [[k, list(v)] for k, v in me.report]])
    return rows


def write(path: Path, data) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    raw = json.dumps(data, ensure_ascii=False, separators=(",", ":")).encode("utf-8")
    path.write_bytes(gzip.compress(raw, 9, mtime=0))
    print(path.name, len(raw) // 1024, "КБ →", path.stat().st_size // 1024, "КБ")


pack = {
    "ui": UI, "target": TARGET, "prologue": list(st.PROLOGUE), "intro": [{"art": a, "n": n, "text": list(t)} for a, n, t in st.INTRO], "prompts": {k: tr(v) for k, v in PROMPTS_RU.items()}, "parts": {p: tr(sheet.part_name(p)) for p in x.PARTS},
    "names": {t: tr(sheet.theme_name(t)) for t in ("family", "food", "home", "travel", "service", "study", "leisure", "nature", "work", "final")},
    "cast": {who: {"name": [name[2] if u == "uk" else name[1] if u == "ru" else name[0] for u in UI], "about": list(about)} for who, (name, about) in fr.CAST.items()},
    "frames": [{"theme": t, "text": list(text), "page": fr.PAGES[n // fr.PER_PAGE], "box": list(fr.BOXES[n // fr.PER_PAGE][n % fr.PER_PAGE])} for n, (t, text) in enumerate(fr.FRAMES)],
    "themes": [theme_pack(t) for t in x.THEMES],
}
for who in fr.CAST:
    assert pack["cast"][who]["name"] == [st.name(who, u) for u in UI]
pack["final"] = {"story": {k: list(v) for k, v in st.FINAL.items()}, "heading": HEADING}
pack["sectors"] = sectors()
write(OUT / "a1.json.gz", pack)
write(OUT / "testdata" / "parity.json.gz", parity(pack))
write(OUT / "testdata" / "sectors.json.gz", sector_parity())
