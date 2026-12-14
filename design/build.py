"""Builds the clickable design prototype: python design/build.py"""
from pathlib import Path

OUT = Path(__file__).resolve().parent

ICONS = {
    "home": '<path d="M4 11 12 4l8 7v9h-5v-6H9v6H4z"/>',
    "trail": '<circle cx="5" cy="19" r="2"/><circle cx="19" cy="5" r="2"/><path d="M7 19h8a3 3 0 0 0 0-6H9a3 3 0 0 1 0-6h8"/>',
    "tasks": '<path d="M4 6h2M10 6h10M4 12h2M10 12h10M4 18h2M10 18h10"/>',
    "board": '<path d="M5 20v-8M12 20V4M19 20v-11"/>',
    "user": '<circle cx="12" cy="8" r="4"/><path d="M4 21c1-5 15-5 16 0"/>',
    "users": '<circle cx="9" cy="8" r="3.5"/><path d="M2.5 20c1-5 12-5 13 0M16 5a3.5 3.5 0 0 1 0 6.6M18.5 15.5c2 .8 3 2.4 3 4.5"/>',
    "check": '<path d="M5 12.5 10 17 19 7"/>',
    "play": '<path d="M8 5v14l11-7z"/>',
    "lock": '<rect x="5" y="11" width="14" height="9" rx="2"/><path d="M8 11V8a4 4 0 0 1 8 0v3"/>',
    "book": '<path d="M12 6c-2-1.5-5-2-8-1.5v13c3-.5 6 0 8 1.5 2-1.5 5-2 8-1.5v-13c-3-.5-6 0-8 1.5zM12 6v13"/>',
    "file": '<path d="M6 3h8l4 4v14H6zM14 3v5h4M12 11v6M9.5 14.5 12 17l2.5-2.5"/>',
    "bulb": '<path d="M9 18h6M10 21h4M12 3a6 6 0 0 0-3.5 10.9V15h7v-1.1A6 6 0 0 0 12 3z"/>',
    "search": '<circle cx="11" cy="11" r="6"/><path d="m16 16 4 4"/>',
    "sun": '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M2 12h2M20 12h2M5 5l1.5 1.5M17.5 17.5 19 19M19 5l-1.5 1.5M6.5 17.5 5 19"/>',
    "alert": '<path d="M12 3 2 20h20zM12 10v4M12 17v.5"/>',
    "log": '<path d="M6 3h12v18H6zM9 8h6M9 12h6M9 16h4"/>',
    "topic": '<path d="M3 7h7l2 2h9v10H3z"/>',
    "shield": '<path d="M12 3 5 6v5c0 5 3 8 7 10 4-2 7-5 7-10V6z"/>',
    "attack": '<path d="m5 19 9-9M11 5h8v8M5 13l6 6"/>',
}


def ico(name):
    return f'<svg class="ico" viewBox="0 0 24 24" aria-hidden="true">{ICONS[name]}</svg>'


MARK = ('<svg viewBox="0 0 32 32" aria-hidden="true"><rect x="1" y="1" width="30" height="30" rx="9" fill="none" stroke="currentColor" stroke-width="1.5" opacity=".35"/>'
        '<path d="M8 24h9a4 4 0 0 0 0-8h-3a4 4 0 0 1 0-8h9" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round"/>'
        '<circle cx="8" cy="24" r="2.6" fill="currentColor"/><circle cx="24" cy="8" r="3.4" fill="currentColor"/></svg>')


def logo(href="landing.html"):
    return f'<a class="logo" href="{href}">{MARK}<span>Black<em>Trail</em></span></a>'


def diff(level):
    name = {1: "Легке", 2: "Середнє", 3: "Складне"}[level]
    return f'<span class="diff diff-{level}"><i aria-hidden="true"><b></b><b></b><b></b></i>{name}</span>'


def av(name, n, big=False):
    return f'<span class="avatar av-{n}{" avatar-lg" if big else ""}" aria-hidden="true">{name[:2]}</span>'


def st(states, default):
    """Attributes of a block that exists only in some prototype states."""
    return f' data-show="{states}"' + ("" if default in states.split() else " hidden")


def trail(marks, label):
    cls = {"d": ' class="done"', "n": ' class="now"', "t": ""}
    return f'<ol class="trail" aria-label="{label}">' + "".join(f"<li{cls[m]}></li>" for m in marks) + "</ol>"


def page(name, title, body, states=(), css=(), scripts=("assets/bt.js",)):
    bar = ""
    if states is not None:
        buttons = "".join(f'<button type="button" data-state="{k}">{v}</button>' for k, v in states)
        bar = f'<div class="proto" role="group" aria-label="Стани прототипу"><a href="index.html">☰ екрани</a>{buttons}<button type="button" data-theme>тема</button></div>'
    sheets = "".join(f'<link rel="stylesheet" href="{c}">' for c in ("assets/bt.css", *css))
    js = "".join(f'<script src="{s}" defer></script>' for s in scripts)
    html = f"""<!DOCTYPE html>
<html lang="uk">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{title} · BlackTrail</title>
<!-- Prototype only: the product serves fonts from its own origin. -->
<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=IBM+Plex+Sans:wght@400;500;600&family=JetBrains+Mono:wght@400;500;600&family=Unbounded:wght@500;600&display=swap">
{sheets}
{js}
</head>
<body{' class="has-proto"' if bar else ''}>
<a class="skip" href="#content">До змісту</a>
{body}
{bar}
</body>
</html>
"""
    (OUT / name).write_text(html, encoding="utf-8", newline="\n")


LEARNER_NAV = [("dashboard", "dashboard.html", "home", "Мій шлях"), ("tracks", "track.html", "trail", "Треки"),
               ("tasks", "tasks.html", "tasks", "Завдання"), ("board", "leaderboard.html", "board", "Лідерборд"),
               ("profile", "profile.html", "user", "Профіль")]
ADMIN_NAV = [("a-tasks", "admin-tasks.html", "tasks", "Завдання"), ("a-topics", "admin-topics.html", "topic", "Теми"),
             ("a-articles", "admin-articles.html", "book", "Статті"), ("a-users", "admin-users.html", "users", "Люди"),
             ("a-stats", "admin-attempts.html", "log", "Спроби")]


def shell(active, content, admin=False, who=None):
    nav = ADMIN_NAV if admin else LEARNER_NAV
    cur = lambda key: ' aria-current="page"' if key == active else ""
    links = "".join(f'<a href="{h}"{cur(k)}>{ico(i)}<span>{t}</span></a>' for k, h, i, t in nav)
    foot = (f'<a href="dashboard.html">{ico("home")}<span>На сайт</span></a>' if admin else
            f'<a href="settings.html"{cur("settings")}>{ico("sun")}<span>Налаштування</span></a>'
            f'<a href="admin-tasks.html">{ico("shield")}<span>Адмінка</span></a>')
    def signed(points):
        return f'<span class="chip num">{points} балів</span><a href="profile.html" aria-label="Мій профіль">{av("olena", 1)}</a>'

    right = signed(240)
    if who:  # prototype states where the header differs: (states, default state, points or None for a guest)
        right = "".join(f'<span class="row"{st(states, default)}>'
                        + ('<a class="btn btn-sm" href="login.html">Увійти</a>' if points is None else signed(points)) + "</span>"
                        for states, default, points in who)
    if admin:
        right = '<span class="admin-tag">АДМІН</span>' + av("admin", 4)
    return f"""<div class="app">
<aside class="side">{logo("admin-tasks.html" if admin else "dashboard.html")}
<nav class="nav" aria-label="Головна навігація">{links}</nav>
<nav class="nav side-foot" aria-label="Додатково">{foot}</nav></aside>
<div>
<header class="topbar">{logo()}<span class="grow"></span><button type="button" class="btn btn-sm btn-ghost wide-only" data-toast="Мова: у продукті перемикає UK та EN">UK</button><button type="button" class="btn btn-sm btn-ghost btn-icon" data-theme aria-label="Змінити тему">{ico("sun")}</button>{right}</header>
<main class="main" id="content">{content}</main>
</div>
<nav class="bottom" aria-label="Навігація">{links}</nav>
</div>"""


def public(content):
    return f"""<header class="public-top">{logo()}<nav aria-label="Головна навігація"><a href="track.html">Треки</a><a href="tasks.html">Завдання</a><a href="leaderboard.html">Лідерборд</a></nav>
<button type="button" class="btn btn-sm btn-ghost btn-icon" data-theme aria-label="Змінити тему">{ico("sun")}</button><a class="btn btn-sm" href="login.html">Увійти</a></header>
<main id="content">{content}</main>"""


# ---------------------------------------------------------------- data
# (title, topic key, topic, track, difficulty, points, status, excerpt)
TASKS = [
    ("Перший запит", "web", "Як працює веб", "attack", 1, 20, "done", "Надішліть запит руками й прочитайте, що відповідає сервер."),
    ("Заголовки, що говорять зайве", "web", "Як працює веб", "attack", 1, 40, "done", "Сервер розповідає про себе більше, ніж мав би."),
    ("Метод має значення", "web", "Як працює веб", "attack", 1, 60, "done", "Та сама адреса поводиться по-різному на GET і OPTIONS."),
    ("Коментар у коді сторінки", "paths", "Приховані шляхи", "attack", 1, 40, "done", "Те, чого не видно на сторінці, може бути в її коді."),
    ("Забута резервна копія", "paths", "Приховані шляхи", "attack", 2, 100, "started", "Старий сайт прибрали, але адміністратор поспішав."),
    ("Відкритий каталог", "paths", "Приховані шляхи", "attack", 2, 80, "new", "Сервер сам показує список файлів, якщо його не зупинити."),
    ("Чужий кошик", "cookie", "Cookie та сесії", "attack", 2, 80, "new", "Крамниця вірить усьому, що написано в cookie."),
    ("Підписана cookie", "cookie", "Cookie та сесії", "attack", 3, 150, "new", "Підпис є, але секрет занадто простий."),
    ("Повтор сесії", "cookie", "Cookie та сесії", "attack", 3, 120, "new", "Вихід із системи не завершує сесію на сервері."),
    ("Обхід форми входу", "sql", "SQL-ін’єкції", "attack", 2, 100, "new", "Форма входу склеює ваш текст із запитом."),
    ("Витяг таблиці", "sql", "SQL-ін’єкції", "attack", 3, 160, "new", "Пошук по товарах віддає більше, ніж товари."),
    ("Хто стукав уночі", "logs", "Читання логів", "defence", 1, 40, "done", "Знайдіть у журналі адресу, з якої почалася атака."),
    ("Підбір пароля в журналі", "logs", "Читання логів", "defence", 2, 80, "new", "Відрізніть забудькуватого користувача від перебору."),
    ("Слід веб-сканера", "logs", "Читання логів", "defence", 2, 80, "new", "Один клієнт за хвилину запитав двісті неіснуючих сторінок."),
    ("Параметризований запит", "fix", "Закриваємо дірки", "defence", 2, 100, "new", "Виправте запит так, щоб ін’єкція перестала працювати."),
    ("Заголовки безпеки", "fix", "Закриваємо дірки", "defence", 1, 40, "new", "Які заголовки захищають цю сторінку, а яких бракує?"),
]
BOARD = [("kernel_fox", 6, 1290, 16), ("mriya", 3, 1130, 14), ("0xTaras", 2, 970, 13), ("quiet_owl", 4, 720, 10),
         ("packet.nina", 5, 560, 9), ("dmytro-k", 2, 310, 6), ("olena", 1, 240, 5), ("sva", 3, 180, 4),
         ("newline", 4, 120, 3), ("bohdan_r", 6, 60, 2)]
STATE_ICON = {"done": ("state-done", "check", "Пройдено"), "started": ("state-now", "play", "Розпочато"), "new": ("", "lock", "Не розпочато")}


def status_chip(s):
    return {"done": '<span class="chip chip-ok">✓ Пройдено</span>', "started": '<span class="chip chip-attack">▶ Розпочато</span>',
            "new": '<span class="chip">○ Нове</span>'}[s]


def task_row(t):
    cls, _, label = STATE_ICON[t[6]]
    mark = {"done": ico("check"), "started": ico("play"), "new": ""}[t[6]]
    return (f'<li><span class="state {cls}" title="{label}">{mark}<span class="sr">{label}</span></span>'
            f'<span class="grow"><a class="title" href="task.html">{t[0]}</a></span>{diff(t[4])}<span class="chip num">{t[5]}</span></li>')


def skeleton_cards(n=3):
    return '<div class="grid-3" aria-busy="true" aria-label="Завантаження">' + (
        '<div class="card stack"><span class="skeleton sk-third"></span><span class="skeleton sk-lg"></span><span class="skeleton"></span><span class="skeleton sk-half"></span></div>' * n) + "</div>"


def load_error(what):
    return (f'<div class="empty">{ico("alert")}<h2>Не вдалося завантажити {what}</h2>'
            '<p>Це помилка з нашого боку, ваш прогрес на місці. Код запиту: <code>req-7f3a91</code>.</p>'
            '<button type="button" class="btn btn-primary" data-toast="Повторний запит">Спробувати ще раз</button></div>')


# ---------------------------------------------------------------- landing
def landing():
    nodes = [(40, 250, "done", "HTTP"), (150, 196, "done", "Шляхи"), (250, 232, "now", "Cookie"), (360, 150, "", "SQL"), (440, 62, "", "Логи")]
    dots = "".join(
        f'<g class="{c}"><circle cx="{x}" cy="{y}" r="{17 if c == "now" else 13}" fill="{"currentColor" if c else "none"}" stroke="currentColor" stroke-width="3"/>'
        f'<text x="{x}" y="{y + 42}" text-anchor="middle" fill="currentColor" font-size="15">{t}</text></g>' for x, y, c, t in nodes)
    art = (f'<svg class="map" viewBox="0 0 490 320" role="img" aria-label="Тропа навчання: HTTP, приховані шляхи, cookie, SQL, логи">'
           '<path d="M40 250 C100 250 90 196 150 196 S200 232 250 232 S300 150 360 150 S390 62 440 62" fill="none" stroke="currentColor" stroke-width="3" stroke-dasharray="7 9"/>'
           f'{dots}</svg>')
    benefits = [("book", "Спочатку зрозуміти", "До кожного завдання є коротка стаття. Не треба гуглити, з чого почати."),
                ("trail", "Видно, куди далі", "Теми йдуть тропою. Кнопка «Продовжити» веде туди, де ви зупинилися."),
                ("bulb", "Підказки без штрафу", "Застрягли — відкривайте по одній. Бали за це не знімають."),
                ("shield", "Атака і захист", "Два треки: знайти слабке місце і помітити, коли його шукають у вас.")]
    cards = "".join(f'<div class="card"><p class="accent">{ico(i)}</p><h3>{h}</h3><p class="muted small">{p}</p></div>' for i, h, p in benefits)
    cats = [("attack", "Як працює веб", "3 завдання", 1), ("attack", "Приховані шляхи", "3 завдання", 2), ("attack", "SQL-ін’єкції", "2 завдання", 3),
            ("defence", "Читання логів", "3 завдання", 2), ("defence", "Закриваємо дірки", "2 завдання", 2)]
    topics = "".join(
        f'<a class="card card-link" href="topic.html"><div class="row between"><span class="chip chip-{t}">{"⚔ Атака" if t == "attack" else "⛨ Захист"}</span>{diff(d)}</div><h3>{n}</h3><p class="muted small">{c}</p></a>'
        for t, n, c, d in cats)
    body = f"""<div class="wrap">
<section class="hero"><div class="stack-lg">
<p class="eyebrow">Практична кібербезпека · UK / EN</p>
<h1>Пройдіть тропу від першого запиту до <em>знайденої вразливості</em></h1>
<p class="lead">BlackTrail вчить на завданнях: прочитали коротку статтю, спробували самі, отримали прапор і бачите наступний крок.</p>
<div class="row"><a class="btn btn-primary" href="task.html?state=guest">Спробувати перше завдання</a><a class="btn" href="register.html">Зареєструватися</a></div>
<p class="small muted">Читати статті й умови можна без реєстрації. Email не потрібен.</p>
</div><div class="card">{art}</div></section>

<section class="section"><h2>Чому тут легше вчитися</h2><div class="grid-3">{cards}</div></section>

<section class="section"><h2>Як виглядає завдання</h2><p class="muted">Умова, підключення, відповідь і підказки — на одному екрані.</p>
<div class="grid-2"><div class="card stack"><div class="row between"><h3>Забута резервна копія</h3>{diff(2)}</div>
<p class="muted small">Невелика крамниця переїхала на новий рушій. Старий сайт прибрали, але адміністратор поспішав. Знайдіть, що він залишив на сервері.</p>
<pre>$ curl http://lab.example.test:8080/robots.txt
User-agent: *
Disallow: /old-shop/</pre></div>
<div class="card stack"><p class="label">Прапор резервної копії</p><p class="input mono muted">BT{{...}}</p><p class="alert alert-ok"><span class="ok">✓</span><span>Зараховано: +60 балів. Завдання пройдено.</span></p><a class="btn btn-block" href="task.html">Відкрити приклад</a></div></div></section>

<section class="section"><h2>Теми</h2><p class="muted">Два треки, теми по порядку.</p><div class="grid-3">{topics}</div></section>

<section class="section"><div class="card card-accent row between"><div><h2>Перший крок займає п’ять хвилин</h2><p class="muted">Прочитайте про HTTP і надішліть свій перший запит.</p></div><a class="btn btn-primary" href="register.html">Почати</a></div></section>
<footer class="foot row between">{logo()}<span>Навчайтеся тільки на власних системах і навчальних стендах.</span><span class="row"><a href="leaderboard.html">Лідерборд</a><a href="login.html">Увійти</a></span></footer>
</div>"""
    page("landing.html", "Навчальна CTF-платформа", public(body), states=())


# ---------------------------------------------------------------- auth
def pwd_field(ident, label, auto, help_="", state="", err=""):
    bad = f'<p class="error" id="{ident}-e"{st(state, "default")}>✕ {err}</p>' if err else ""
    hint = f'<p class="help">{help_}</p>' if help_ else ""
    return f'<div class="field"><label for="{ident}">{label}</label><input class="input" id="{ident}" type="password" autocomplete="{auto}" required minlength="8">{hint}{bad}</div>'


def auth():
    login = f"""<div class="auth"><div class="card auth-card stack">
<div><h1>Вхід</h1><p class="muted small">Після входу повернетесь туди, звідки прийшли.</p></div>
<p class="alert alert-err" role="alert"{st("wrong", "default")}><span class="err">✕</span><span>Невірний нік або пароль.</span></p>
<p class="alert alert-warn" role="alert"{st("limit", "default")}><span class="warn">!</span><span>Забагато спроб. Спробуйте знову через 45 секунд.</span></p>
<p class="alert alert-ok" role="status"{st("success", "default")}><span class="ok">✓</span><span>Вхід виконано. Повертаємо вас до завдання «Забута резервна копія»…</span></p>
<form id="login-form" class="stack" novalidate>
<div class="field"><label for="nick">Нік</label><input class="input" id="nick" autocomplete="username" required minlength="3" placeholder="olena"><p class="error"{st("invalid", "default")}>✕ Введіть нік і пароль</p></div>
{pwd_field("pass", "Пароль", "current-password")}
<button class="btn btn-primary btn-block" type="submit"{st("default invalid wrong limit success", "default")}>Увійти</button>
<button class="btn btn-primary btn-block" type="button" aria-busy="true" disabled{st("loading", "default")}>Перевіряємо…</button>
</form>
<p class="small row between"><a href="reset.html">Забули пароль?</a><a href="register.html">Створити акаунт</a></p></div></div>"""
    page("login.html", "Вхід", public(login), states=[("default", "форма"), ("invalid", "порожньо"), ("wrong", "невірно"), ("limit", "ліміт"), ("loading", "завантаження"), ("success", "успіх")])

    register = f"""<div class="auth"><div class="card auth-card stack">
<div><h1>Реєстрація</h1><p class="muted small">Тільки нік і пароль. Email не питаємо.</p></div>
<p class="alert alert-ok" role="status"{st("success", "default")}><span class="ok">✓</span><span>Акаунт створено. Повертаємо вас до завдання…</span></p>
<form id="register-form" class="stack" novalidate>
<div class="field"><label for="nick">Нік</label><input class="input" id="nick" autocomplete="username" required minlength="3" maxlength="32">
<p class="help">3–32 символи: латиниця, цифри, _ . -  Нік бачать усі, змінити його самому не можна.</p>
<p class="error"{st("invalid", "default")}>✕ Щонайменше 3 символи</p><p class="error"{st("taken", "default")}>✕ Нік «olena» вже зайнятий</p></div>
{pwd_field("pass", "Пароль", "new-password", "Щонайменше 8 символів.", "invalid", "Щонайменше 8 символів")}
<button class="btn btn-primary btn-block" type="submit"{st("default invalid taken success", "default")}>Створити акаунт</button>
<button class="btn btn-primary btn-block" type="button" aria-busy="true" disabled{st("loading", "default")}>Створюємо…</button>
</form>
<p class="small">Вже є акаунт? <a href="login.html">Увійти</a></p></div></div>"""
    page("register.html", "Реєстрація", public(register), states=[("default", "форма"), ("invalid", "помилки"), ("taken", "нік зайнятий"), ("loading", "завантаження"), ("success", "успіх")])

    reset = f"""<div class="auth"><div class="card auth-card stack">
<div{st("forgot", "forgot")}><h1>Забули пароль?</h1>
<p>Пошти на платформі немає, тому лист для відновлення ми не надішлемо.</p>
<p>Попросіть адміністратора скинути пароль. Ви отримаєте <strong>тимчасовий пароль</strong>, увійдете з ним і одразу задасте новий.</p></div>
<a class="btn btn-block" href="login.html"{st("forgot", "forgot")}>Повернутися до входу</a>
<form class="stack"{st("change changed", "forgot")}><h1>Задайте новий пароль</h1><p class="alert alert-warn"><span class="warn">!</span><span>Ви увійшли з тимчасовим паролем. Далі можна буде тільки після зміни.</span></p>
<p class="alert alert-ok" role="status"{st("changed", "forgot")}><span class="ok">✓</span><span>Пароль змінено. Інші сесії завершено.</span></p>
{pwd_field("n1", "Новий пароль", "new-password", "Щонайменше 8 символів.")}{pwd_field("n2", "Повторіть пароль", "new-password")}
<button type="button" class="btn btn-primary btn-block" data-state="changed">Зберегти пароль</button></form></div></div>"""
    page("reset.html", "Відновлення доступу", public(reset), states=[("forgot", "забув пароль"), ("change", "тимчасовий пароль"), ("changed", "успіх")])


# ---------------------------------------------------------------- learner
def dashboard():
    recent = [("Коментар у коді сторінки", 40, "сьогодні, 14:20"), ("Хто стукав уночі", 40, "вчора"), ("Метод має значення", 60, "12 грудня")]
    rec = "".join(f'<li><span class="state state-done">{ico("check")}</span><span class="grow"><a class="title" href="task.html">{n}</a><br><span class="xs muted">{d}</span></span><span class="chip chip-ok num">+{p}</span></li>' for n, p, d in recent)
    nxt = "".join(task_row(TASKS[i]) for i in (5, 6))
    ok = f"""<div class="stack-lg">
<section class="card card-accent" aria-labelledby="cont"><div class="row between"><div class="grow"><p class="eyebrow">Ви тут · Атака / Приховані шляхи</p><h2 id="cont">Забута резервна копія</h2>
<p class="muted small">Залишилося 1 питання з 2 · ще 60 балів</p></div><a class="btn btn-primary" href="task.html">Продовжити</a></div>
{trail("ddddnttttttt"[:11], "Трек «Атака»: пройдено 4 з 11 завдань")}</section>
<div class="kpis"><div class="kpi"><span>Балів</span><strong class="num">240</strong></div><div class="kpi"><span>Завдань пройдено</span><strong class="num">5<small class="muted">/16</small></strong></div>
<div class="kpi"><span>Місце в рейтингу</span><strong class="num">7<small class="muted">/42</small></strong></div><div class="kpi"><span>Тем завершено</span><strong class="num">1<small class="muted">/6</small></strong></div></div>
<div class="cols"><div class="stack">
<section class="card"><div class="card-head"><h2>Далі на тропі</h2><a class="small" href="tasks.html">Усі завдання</a></div><ul class="items">{nxt}</ul></section>
<section class="card"><div class="card-head"><h2>Треки</h2></div><div class="stack">
<div><div class="row between small"><a href="track.html">⚔ Атака</a><span class="muted num">4 з 11</span></div><progress value="4" max="11">4 з 11</progress></div>
<div class="track-defence"><div class="row between small"><a href="track.html">⛨ Захист</a><span class="muted num">1 з 5</span></div><progress value="1" max="5">1 з 5</progress></div></div></section></div>
<div class="stack"><section class="card"><div class="card-head"><h2>Останні розв’язання</h2></div><ul class="items">{rec}</ul></section>
<section class="card"><div class="card-head"><h2>Пройдені теми</h2></div><p><span class="chip chip-ok">✓ Як працює веб</span></p><p class="small muted">Наступна позначка з’явиться, коли пройдете «Приховані шляхи».</p></section></div></div></div>"""
    new = f"""<div class="stack-lg"><section class="card card-accent"><p class="eyebrow">Перший крок</p><h2>Ще немає жодного розв’язаного завдання</h2>
<p class="muted">Почніть зі статті про HTTP (5 хвилин), а тоді надішліть перший запит.</p><div class="row"><a class="btn btn-primary" href="article.html">Почати зі статті</a><a class="btn" href="task.html">Одразу до завдання</a></div></section>
<div class="kpis"><div class="kpi"><span>Балів</span><strong>0</strong></div><div class="kpi"><span>Завдань пройдено</span><strong>0<small class="muted">/16</small></strong></div><div class="kpi"><span>Місце в рейтингу</span><strong>—</strong></div></div></div>"""
    body = f"""<div class="page-head"><h1>Мій шлях</h1></div>
<div{st("ok", "ok")}>{ok}</div><div{st("new", "ok")}>{new}</div><div{st("loading", "ok")}>{skeleton_cards()}</div><div{st("error", "ok")}>{load_error("ваш прогрес")}</div>"""
    page("dashboard.html", "Мій шлях", shell("dashboard", body, who=[("ok loading error", "ok", 240), ("new", "ok", 0)]), states=[("ok", "є прогрес"), ("new", "новачок"), ("loading", "завантаження"), ("error", "помилка")])


def catalog():
    cards = ""
    for i, (name, tk, topic, tr, d, p, s, ex) in enumerate(TASKS):
        cards += (f'<li class="card task-card{" is-done" if s == "done" else ""}" data-order="{i}" data-track="{tr}" data-topic="{tk}" data-diff="{d}" data-points="{p}" data-status="{s}">'
                  f'<div class="row between"><span class="chip chip-{tr}">{"⚔" if tr == "attack" else "⛨"} {topic}</span><span class="mono small num">{p} б.</span></div>'
                  f'<h3><a href="task.html">{name}</a></h3><p>{ex}</p><div class="row between">{diff(d)}{status_chip(s)}</div></li>')

    def checks(group, opts):
        return "".join(f'<label class="check"><input type="checkbox" name="{group}" value="{v}">{t}</label>' for v, t in opts)

    topics = dict((t[1], t[2]) for t in TASKS)
    options = "".join(f'<option value="{k}">{v}</option>' for k, v in topics.items())
    body = f"""<div class="page-head"><div><h1>Завдання</h1><p class="muted small">Показано <span id="count" class="num">16</span> з 16</p></div>
<div class="row"><label class="sr" for="q">Пошук</label><input class="input grow" id="q" type="search" placeholder="Назва або тема">
<label class="sr" for="sort">Сортування</label><select id="sort" class="grow"><option value="path">За порядком тропи</option><option value="easy">Спочатку легкі</option><option value="points">Більше балів</option></select></div></div>
<div class="catalog"><aside class="filters card" aria-label="Фільтри"><button type="button" class="btn btn-sm btn-block filters-toggle" id="filters-toggle" aria-expanded="false">Фільтри</button>
<div class="filters-body"><form id="filters">
<fieldset><legend>Трек</legend>{checks("track", [("attack", "⚔ Атака"), ("defence", "⛨ Захист")])}</fieldset>
<fieldset><legend>Складність</legend>{checks("diff", [("1", diff(1)), ("2", diff(2)), ("3", diff(3))])}</fieldset>
<fieldset><legend>Статус</legend>{checks("status", [("new", "Нові"), ("started", "Розпочаті"), ("done", "Пройдені")])}</fieldset>
<fieldset><legend>Тема</legend><select id="topic" aria-label="Тема"><option value="">Усі теми</option>{options}</select></fieldset>
</form><button type="button" class="btn btn-sm btn-block" id="reset">Скинути фільтри</button></div></aside>
<div><ul class="grid-3" id="tasks"{st("ok", "ok")}>{cards}</ul>
<div id="none" hidden><div class="empty">{ico("search")}<h2>Нічого не знайдено</h2><p>Приберіть частину фільтрів або змініть запит.</p></div></div>
<div{st("loading", "ok")}>{skeleton_cards(6)}</div><div{st("error", "ok")}>{load_error("завдання")}</div>
<div{st("empty", "ok")}><div class="empty">{ico("tasks")}<h2>Завдань ще немає</h2><p>Автори їх готують. Поки що можна почитати статті.</p><a class="btn" href="article.html">До статей</a></div></div></div></div>"""
    page("tasks.html", "Завдання", shell("tasks", body), states=[("ok", "список"), ("loading", "завантаження"), ("empty", "порожньо"), ("error", "помилка")])


def track():
    def station(cls, n, name, note, rows, article):
        mark = "✓" if cls == "done" else str(n)
        art = f'<li><span class="state">{ico("book")}</span><span class="grow"><a class="title" href="article.html">{article}</a></span><span class="chip">стаття</span></li>' if article else ""
        return (f'<li class="{cls}"><span class="node" aria-hidden="true">{mark}</span><section class="card{" card-accent" if cls == "now" else ""}">'
                f'<div class="card-head"><h2><a href="topic.html">{name}</a></h2><span class="chip num">{note}</span></div><ul class="items">{art}{rows}</ul></section></li>')

    def rows(key):
        return "".join(task_row(t) for t in TASKS if t[1] == key)

    attack = (station("done", 1, "Як працює веб", "3 з 3", rows("web"), "HTTP: запит і відповідь")
              + station("now", 2, "Приховані шляхи", "1 з 3", rows("paths"), "Що розповідає robots.txt")
              + station("", 3, "Cookie та сесії", "0 з 3", rows("cookie"), "Як сайт вас упізнає")
              + station("", 4, "SQL-ін’єкції", "0 з 2", rows("sql"), "Коли текст стає кодом"))
    defence = (station("now", 1, "Читання логів", "1 з 3", rows("logs"), "Що пише веб-сервер")
               + station("", 2, "Закриваємо дірки", "0 з 2", rows("fix"), "Захист від ін’єкцій"))
    body = f"""<div class="page-head"><div><p class="eyebrow">Трек</p><h1 data-for="attack">Атака: знайди слабке місце</h1><h1 data-for="defence" hidden>Захист: помічай і зупиняй</h1></div>
<div class="segment" role="group" aria-label="Трек"><button type="button" data-track="attack" aria-pressed="true">⚔ Атака</button><button type="button" data-track="defence" aria-pressed="false">⛨ Захист</button></div></div>
<div class="stack" data-for="attack"><p class="muted">Пройдено 4 з 11 завдань</p><progress value="4" max="11">4 з 11</progress></div>
<div class="stack" data-for="defence" hidden><p class="muted">Пройдено 1 з 5 завдань</p><progress value="1" max="5">1 з 5</progress></div>
<p class="small muted">Теми не замикаються: можна почати з будь-якої.</p>
<ol class="path" data-for="attack">{attack}</ol><ol class="path" data-for="defence" hidden>{defence}</ol>"""
    page("track.html", "Треки", shell("tracks", body), states=())

    topic_body = f"""<p class="crumbs"><a href="track.html">⚔ Атака</a> / Приховані шляхи</p>
<div class="page-head"><div><h1>Приховані шляхи</h1><p class="muted">Що на сервері є, але на сторінках не показано.</p></div><span class="chip num">1 з 3 пройдено</span></div>
<progress value="1" max="3">1 з 3</progress>
<div class="cols"><section class="card"><div class="card-head"><h2>Завдання</h2></div><ul class="items">{rows("paths")}</ul></section>
<section class="card"><div class="card-head"><h2>Прочитати</h2></div><ul class="items"><li><span class="state">{ico("book")}</span><span class="grow"><a class="title" href="article.html">Що розповідає robots.txt</a><br><span class="xs muted">4 хв читання</span></span></li></ul></section></div>"""
    page("topic.html", "Приховані шляхи", shell("tracks", topic_body), states=())


def article():
    body = f"""<p class="crumbs"><a href="track.html">⚔ Атака</a> / <a href="topic.html">Приховані шляхи</a></p>
<div class="solve"><article class="prose card"><h1>Що розповідає robots.txt</h1><p class="muted small">4 хв читання</p>
<p>Файл <code>robots.txt</code> лежить у корені сайту й підказує пошуковим роботам, куди їм не заходити. Це прохання, а не захист: прочитати його може будь-хто.</p>
<h2 id="s1">Як виглядає файл</h2><pre>User-agent: *
Disallow: /admin/
Disallow: /old-shop/</pre>
<p>Кожен рядок <code>Disallow</code> — це адреса, яку власник не хотів би бачити в пошуку. Для дослідника це список місць, які варто перевірити першими.</p>
<h2 id="s2">Чому це небезпечно</h2><p>Якщо каталог закрито тільки записом у <code>robots.txt</code>, він відкритий. Доступ має обмежувати сервер: перевіркою прав або тим, що файлу там просто немає.</p>
<h2 id="s3">Що робити власнику</h2><ul><li>Прибирати резервні копії з веб-каталогу.</li><li>Не перелічувати в <code>robots.txt</code> те, що треба приховати.</li></ul></article>
<aside class="work stack"><nav class="card" aria-label="Зміст статті"><h2 class="label">Зміст</h2><p class="small"><a href="#s1">Як виглядає файл</a></p><p class="small"><a href="#s2">Чому це небезпечно</a></p><p class="small"><a href="#s3">Що робити власнику</a></p></nav>
<div class="card"><h2 class="label">Спробуйте на практиці</h2><ul class="items">{task_row(TASKS[4])}</ul></div></aside></div>"""
    page("article.html", "Що розповідає robots.txt", shell("tracks", body), states=())


def task():
    d = "open"
    signed = "open empty wrong correct solved limit expired"
    form_states = "open empty wrong limit expired"
    body = f"""<p class="crumbs"><a href="track.html">⚔ Атака</a> / <a href="topic.html">Приховані шляхи</a></p>
<div class="page-head"><div class="stack-sm"><h1>Забута резервна копія</h1><div class="row">{diff(2)}<span class="chip num">100 балів</span>
<span class="chip chip-attack"{st("open empty wrong limit expired", d)}>▶ 1 з 2 питань</span><span class="chip chip-ok"{st("correct solved", d)}>✓ Пройдено</span></div></div>
<a class="btn btn-sm" href="#answer"{st(signed, d)}>До відповіді ↓</a></div>
<div class="solve"><div class="stack-lg">
<div class="alert">{ico("book")}<span><strong>Спочатку прочитайте:</strong> <a href="article.html">Що розповідає robots.txt</a> · 4 хв</span></div>
<div class="prose"><p>Невелика крамниця переїхала на новий рушій. Старий сайт прибрали, але адміністратор поспішав. Знайдіть, що він залишив на сервері, і заберіть прапор.</p>
<h2>З чого почати</h2><ol><li>Відкрийте сайт і подивіться, які файли він показує пошуковим роботам.</li><li>Перевірте, чи доступні каталоги, які там заборонено індексувати.</li><li>Пошукайте поруч копії з розширеннями на кшталт <code>.bak</code> або <code>.zip</code>.</li></ol>
<h2>Умови</h2><ul><li>Атакуйте тільки адресу із завдання.</li><li>Перебір паролів не потрібен.</li></ul></div>
<nav class="row between" aria-label="Сусідні завдання"><a class="btn btn-ghost" href="task.html">← Коментар у коді</a><a class="btn btn-ghost" href="task.html">Відкритий каталог →</a></nav></div>

<div class="work stack" id="answer">
<section class="card"{st("guest", d)}><h2 class="label">Щоб відповісти, увійдіть</h2><p class="small muted">Підключення, файли, підказки й перевірка відповідей доступні після входу. Після нього повернетесь сюди.</p>
<div class="row"><a class="btn btn-primary" href="login.html">Увійти</a><a class="btn" href="register.html">Реєстрація</a></div></section>
<section class="card stack-sm"{st(signed, d)}><h2 class="label">Підключення</h2><div class="conn"><code>http://lab.example.test:8080</code><button type="button" class="btn" data-copy="http://lab.example.test:8080">Копіювати</button></div>
<h2 class="label">Файли</h2><ul class="items"><li><span class="accent">{ico("file")}</span><span class="grow"><a class="title" href="#answer">headers.txt</a></span><span class="xs muted num">2 КБ</span></li></ul></section>
<section class="card"{st(signed, d)}>
<div class="question"><h2 class="label">Питання 1 · 40 балів</h2><p class="small">Як називається каталог, заборонений для роботів?</p><p class="ok small">✓ Зараховано: <code>/old-shop/</code></p></div>
<div class="question"><h2 class="label">Питання 2 · 60 балів</h2><p class="small">Який прапор лежить у резервній копії?</p>
<p class="alert alert-warn" role="alert"{st("limit", d)}><span class="warn">!</span><span>Забагато спроб. Наступна через <strong class="num">38 с</strong>.</span></p>
<p class="alert alert-warn" role="alert"{st("expired", d)}><span class="warn">!</span><span>Сесія завершилась. <a href="login.html">Увійдіть знову</a> — ви повернетесь сюди.</span></p>
<form id="flag-form" class="stack-sm" novalidate{st(form_states, d)}><div class="answer"><label class="sr" for="flag">Прапор</label><input class="input mono" id="flag" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder="BT{{...}}" aria-describedby="fmt"><button type="submit" class="btn btn-primary">Перевірити</button></div>
<p class="help" id="fmt">Формат <code>BT{{...}}</code>, регістр важливий. У прототипі вірна відповідь — <code>BT{{demo}}</code>.</p></form>
<div class="verdict" aria-live="polite"><p class="error"{st("empty", d)}>✕ Введіть відповідь</p>
<p class="alert alert-err"{st("wrong", d)}><span class="err">✕</span><span>Не та відповідь. Бали не знімаються, спробуйте ще раз.</span></p>
<div{st("correct", d)}><p class="alert alert-ok"><span class="ok">✓</span><span><strong>Зараховано: +60 балів.</strong> Завдання пройдено, тепер у вас 300.</span></p><p><a class="btn btn-primary btn-block" href="task.html">Далі: Відкритий каталог →</a></p></div>
<p class="alert alert-ok"{st("solved", d)}><span class="ok">✓</span><span>Це питання вже розв’язане 14 грудня. Повторні відповіді балів не додають.</span></p></div></div></section>
<section class="card stack-sm"{st(signed, d)}><h2 class="label">Підказки · безкоштовні, по одній</h2>
<p class="hint-item" tabindex="-1" hidden>1. Почніть з файлу, який читають пошукові роботи.</p>
<p class="hint-item" tabindex="-1" hidden>2. Заборонений у ньому каталог нікуди не зник.</p>
<p class="hint-item" tabindex="-1" hidden>3. Шукайте архів з тією самою назвою, що й каталог.</p>
<button type="button" class="btn btn-block" id="hint">Відкрити підказку (залишилось 3)</button></section></div></div>"""
    page("task.html", "Забута резервна копія", shell("tasks", body, who=[("open empty wrong solved limit expired", d, 240), ("correct", d, 300), ("guest", d, None)]),
         states=[("open", "відкрите"), ("empty", "порожня"), ("wrong", "невірно"), ("correct", "вірно"), ("solved", "вже є"), ("limit", "ліміт"), ("expired", "сесія"), ("guest", "гість")])


def board():
    medal = lambda i: f'<span class="rank medal medal-{i}">{i}</span>' if i <= 3 else f'<span class="rank">{i}</span>'
    rows = "".join(
        f'<tr{" class=me" if n == "olena" else ""}><td data-l="Місце">{medal(i)}</td>'
        f'<td class="lead-cell"><span class="row">{av(n, a)}<a href="profile.html">{n}</a>{"<span class=chip>це ви</span>" if n == "olena" else ""}</span></td>'
        f'<td class="r num" data-l="Завдань">{t}</td><td class="r num" data-l="Балів"><strong>{p}</strong></td></tr>'
        for i, (n, a, p, t) in enumerate(BOARD, 1))
    plain = rows.replace(" class=me", "").replace("<span class=chip>це ви</span>", "")
    table = f'<div class="card card-flush"><table class="table cards board"><caption class="sr">Лідерборд учнів</caption><thead><tr><th scope="col">Місце</th><th scope="col">Учасник</th><th scope="col" class="r">Завдань</th><th scope="col" class="r">Балів</th></tr></thead><tbody>{rows}</tbody></table></div>'
    guest_table = table.replace(rows, plain)
    pager = '<nav class="row between" aria-label="Сторінки"><span class="small muted">1–10 з 42</span><span class="row"><button type="button" class="btn btn-sm" disabled>← Назад</button><button type="button" class="btn btn-sm" data-toast="Наступна сторінка">Далі →</button></span></nav>'
    body = f"""<div class="page-head"><div><h1>Лідерборд</h1><p class="muted small">Лише учні. При рівних балах вище той, хто набрав їх раніше.</p></div></div>
<p class="alert"{st("guest", "ok")}>{ico("user")}<span><a href="register.html">Зареєструйтеся</a>, щоб з’явитися в таблиці.</span></p>
<div class="stack"{st("ok", "ok")}>{table}{pager}</div>
<div class="stack"{st("guest", "ok")}>{guest_table}{pager}</div>
<div{st("empty", "ok")}><div class="empty">{ico("board")}<h2>Поки порожньо</h2><p>Тут з’являться перші, хто розв’яже хоч одне питання.</p><a class="btn btn-primary" href="tasks.html">Стати першим</a></div></div>
<div{st("loading", "ok")}>{skeleton_cards()}</div>"""
    page("leaderboard.html", "Лідерборд", shell("board", body, who=[("ok empty loading", "ok", 240), ("guest", "ok", None)]), states=[("ok", "таблиця"), ("guest", "гість"), ("empty", "порожньо"), ("loading", "завантаження")])


def profile():
    solved = "".join(f'<li><span class="state state-done">{ico("check")}</span><span class="grow"><a class="title" href="task.html">{t[0]}</a><br><span class="xs muted">{t[2]}</span></span>{diff(t[4])}<span class="chip num">{t[5]}</span></li>' for t in TASKS if t[6] == "done")
    body = f"""<section class="card card-accent"><div class="row">{av("olena", 1, big=True)}<div class="grow"><p class="eyebrow">Учасниця тропи</p><h1>olena</h1><p class="muted">Вчуся на тестувальницю, зараз розбираюся з вебом.</p><p class="xs muted">На BlackTrail з 2 грудня 2026</p></div><a class="btn btn-sm" href="settings.html">Редагувати</a></div></section>
<div class="kpis"{st("empty", "ok")}><div class="kpi"><span>Балів</span><strong>0</strong></div><div class="kpi"><span>Місце</span><strong>—</strong></div><div class="kpi"><span>Завдань</span><strong>0</strong></div><div class="kpi"><span>Тем</span><strong>0</strong></div></div>
<div class="kpis"{st("ok", "ok")}><div class="kpi"><span>Балів</span><strong class="num">240</strong></div><div class="kpi"><span>Місце</span><strong class="num">7</strong></div><div class="kpi"><span>Завдань</span><strong class="num">5</strong></div><div class="kpi"><span>Тем</span><strong class="num">1</strong></div></div>
<div class="cols"><section class="card"><div class="card-head"><h2>Розв’язані завдання</h2></div><ul class="items"{st("ok", "ok")}>{solved}</ul>
<div{st("empty", "ok")}><div class="empty">{ico("trail")}<h3>Шлях щойно почався</h3><p>Ще немає розв’язаних завдань.</p></div></div></section>
<div class="stack"{st("ok", "ok")}><section class="card stack"><h2 class="label">За треками</h2><div><div class="row between small"><span>⚔ Атака</span><span class="muted num">4 з 11</span></div><progress value="4" max="11">4 з 11</progress></div>
<div class="track-defence"><div class="row between small"><span>⛨ Захист</span><span class="muted num">1 з 5</span></div><progress value="1" max="5">1 з 5</progress></div></section>
<section class="card"><h2 class="label">Пройдені теми</h2><p><span class="chip chip-ok">✓ Як працює веб</span></p></section></div></div>"""
    page("profile.html", "Профіль olena", shell("profile", f'<div class="stack-lg">{body}</div>', who=[("ok", "ok", 240), ("empty", "ok", 0)]), states=[("ok", "з прогресом"), ("empty", "порожній")])

    settings = f"""<div class="page-head"><h1>Налаштування</h1><p class="only-mobile"><a class="btn btn-sm" href="admin-tasks.html">Адмінка (для авторів)</a></p></div><div class="grid-2">
<form class="card stack"><h2 class="label">Профіль</h2><div class="field"><label for="about">Про себе</label><textarea id="about" maxlength="300">Вчуся на тестувальницю, зараз розбираюся з вебом.</textarea><p class="help">До 300 символів. Нік може змінити тільки адміністратор.</p></div><button type="button" class="btn btn-primary" data-toast="Профіль збережено">Зберегти</button></form>
<form class="card stack"><h2 class="label">Вигляд і мова</h2><div class="field"><label for="lang">Мова</label><select id="lang"><option>Українська</option><option>English</option></select></div>
<div class="field"><label for="th">Тема</label><select id="th"><option>Як у системі</option><option>Темна</option><option>Світла</option></select></div><button type="button" class="btn btn-primary" data-toast="Налаштування збережено">Зберегти</button></form>
<form class="card stack"><h2 class="label">Пароль</h2>{pwd_field("cur", "Поточний пароль", "current-password")}{pwd_field("new", "Новий пароль", "new-password", "Щонайменше 8 символів. Інші сесії буде завершено.")}<button type="button" class="btn" data-toast="Пароль змінено">Змінити пароль</button></form></div>"""
    page("settings.html", "Налаштування", shell("settings", settings), states=())


def errors():
    def block(state, icon, title, text, button):
        return f'<div{st(state, "404")}><div class="empty">{ico(icon)}<h1>{title}</h1><p>{text}</p>{button}</div></div>'

    body = (block("404", "search", "Тут нічого немає", "Сторінку видалено, перенесено або ще не опубліковано.", '<a class="btn btn-primary" href="tasks.html">До завдань</a>')
            + block("403", "lock", "Немає доступу", "Цей розділ тільки для адміністраторів.", '<a class="btn" href="dashboard.html">На головну</a>')
            + block("expired", "user", "Сесія завершилась", "Увійдіть знову — повернемо вас на цю ж сторінку.", '<a class="btn btn-primary" href="login.html">Увійти</a>')
            + block("500", "alert", "Щось зламалося в нас", "Ваш прогрес на місці. Код запиту: <code>req-7f3a91</code>.", '<button type="button" class="btn btn-primary" data-toast="Повторний запит">Спробувати ще раз</button>'))
    page("errors.html", "Помилки", shell("tasks", body), states=[("404", "404"), ("403", "403"), ("expired", "сесія"), ("500", "500")])


# ---------------------------------------------------------------- admin
def admin_table(caption, head, rows):
    ths = "".join(f'<th scope="col">{h}</th>' for h in head)
    trs = ""
    for row in rows:
        tds = "".join(f'<td class="lead-cell">{c}</td>' if i == 0 else f'<td data-l="{head[i]}">{c}</td>' for i, c in enumerate(row))
        trs += f"<tr>{tds}</tr>"
    return f'<div class="card card-flush"><table class="table cards"><caption class="sr">{caption}</caption><thead><tr>{ths}</tr></thead><tbody>{trs}</tbody></table></div>'


def admin():
    pub, draft, arch = '<span class="chip chip-ok">✓ Опубліковано</span>', '<span class="chip chip-warn">✎ Чернетка</span>', '<span class="chip">⊘ Архів</span>'
    edit = '<a class="btn btn-sm" href="admin-task.html">Редагувати</a>'
    rows = [[f'<a href="admin-task.html">{n}</a>', topic, diff(df), pts, s, lang, who, edit] for n, topic, df, pts, s, lang, who in [
        ("Забута резервна копія", "Приховані шляхи", 2, 100, pub, "UK · EN", "admin"), ("Відкритий каталог", "Приховані шляхи", 2, 80, pub, "UK · EN", "iryna"),
        ("Слід веб-сканера", "Читання логів", 2, 80, draft, '<span class="warn">UK · EN †</span>', "iryna"), ("Підписана cookie", "Cookie та сесії", 3, 150, pub, "UK · EN", "admin"),
        ("Старий FTP", "Приховані шляхи", 1, 30, arch, "UK", "admin")]]
    body = f"""<div class="page-head"><div><h1>Завдання</h1><p class="small muted">† — переклад відсутній, учень побачить іншу мову</p></div><a class="btn btn-primary" href="admin-task.html">+ Нове завдання</a></div>
<div class="row"><label class="sr" for="aq">Пошук</label><input class="input grow" id="aq" type="search" placeholder="Назва завдання"><select class="grow" aria-label="Тема"><option>Усі теми</option></select><select class="grow" aria-label="Статус"><option>Усі статуси</option><option>Чернетки</option><option>Опубліковані</option><option>Архів</option></select></div>
<p></p><div{st("ok", "ok")}>{admin_table("Завдання", ["Назва", "Тема", "Складність", "Балів", "Статус", "Мови", "Автор", "Дії"], rows)}</div>
<div{st("empty", "ok")}><div class="empty">{ico("tasks")}<h2>Ще немає завдань</h2><p>Спочатку створіть тему, потім завдання в ній.</p><a class="btn btn-primary" href="admin-topics.html">Створити тему</a></div></div>"""
    page("admin-tasks.html", "Адмінка: завдання", shell("a-tasks", body, admin=True), states=[("ok", "список"), ("empty", "порожньо")])

    def q(n, text, pts, has_answer):
        ph = "залиште порожнім, щоб не змінювати" if has_answer else "BT{...}"
        note = "Відповідь збережено. Переглянути її не можна: у базі лише HMAC." if has_answer else "Відповідь після збереження не показується."
        return f"""<div class="question stack-sm"><div class="row between"><h3>Питання {n}</h3><span class="row"><button type="button" class="btn btn-sm" aria-label="Вище">↑</button><button type="button" class="btn btn-sm" aria-label="Нижче">↓</button><button type="button" class="btn btn-sm btn-danger" data-open="del">Прибрати</button></span></div>
<div class="field"><label for="q{n}">Текст</label><input class="input" id="q{n}" value="{text}"></div>
<div class="split"><div class="field"><label for="a{n}">Відповідь</label><input class="input mono" id="a{n}" placeholder="{ph}"><p class="help">{note}</p></div>
<div class="split"><div class="field"><label for="p{n}">Балів</label><input class="input" id="p{n}" type="number" min="1" value="{pts}"></div><div class="field"><label for="f{n}">Формат-підказка</label><input class="input mono" id="f{n}" value="{'/…/' if n == 1 else 'BT{...}'}"></div></div></div></div>"""

    hints = "".join(f'<li><span class="mono small">{i}</span><span class="grow small">{h}</span><button type="button" class="btn btn-sm" aria-label="Вище">↑</button><button type="button" class="btn btn-sm" aria-label="Нижче">↓</button></li>'
                    for i, h in enumerate(["Почніть з файлу, який читають пошукові роботи.", "Заборонений у ньому каталог нікуди не зник.", "Шукайте архів з назвою каталогу."], 1))
    body = f"""<p class="crumbs"><a href="admin-tasks.html">Завдання</a> / Забута резервна копія</p>
<div class="page-head"><h1>Редагування завдання</h1><div class="tabs" role="tablist" aria-label="Мова контенту"><button type="button" role="tab" aria-selected="true">Українська ✓</button><button type="button" role="tab" aria-selected="false" data-toast="Поля англійською">English ✓</button></div></div>
<p class="alert alert-err" role="alert"{st("errors", "draft")}><span class="err">✕</span><span><strong>Не опубліковано.</strong> Виправте: у питання 2 немає відповіді.</span></p>
<p class="alert alert-ok" role="status"{st("published", "draft")}><span class="ok">✓</span><span>Опубліковано. Учні вже бачать завдання.</span></p>
<div class="editor"><div class="stack">
<section class="card stack"><h2 class="label">Основне</h2><div class="field"><label for="t">Назва</label><input class="input" id="t" value="Забута резервна копія"></div>
<div class="split"><div class="field"><label for="tp">Тема</label><select id="tp"><option>Приховані шляхи</option><option>Як працює веб</option></select></div><div class="field"><label for="df">Складність</label><select id="df"><option>Середнє</option><option>Легке</option><option>Складне</option></select></div></div>
<div class="split"><div class="field"><label for="md">Умова (Markdown)</label><textarea class="mono" id="md" rows="9">Невелика крамниця переїхала на новий рушій.
Старий сайт прибрали, але **адміністратор поспішав**.

## З чого почати
1. Відкрийте сайт...</textarea></div>
<div><p class="label">Попередній перегляд</p><div class="preview small"><p>Невелика крамниця переїхала на новий рушій. Старий сайт прибрали, але <strong>адміністратор поспішав</strong>.</p><h3>З чого почати</h3><p>1. Відкрийте сайт…</p></div></div></div>
<div class="field"><label for="cn">Як підключитися</label><input class="input mono" id="cn" value="http://lab.example.test:8080"></div></section>
<section class="card"><div class="card-head"><h2 class="label">Питання</h2><button type="button" class="btn btn-sm" data-toast="Додано порожнє питання">+ Питання</button></div>{q(1, "Як називається каталог, заборонений для роботів?", 40, True)}{q(2, "Який прапор лежить у резервній копії?", 60, False)}</section>
<section class="card"><div class="card-head"><h2 class="label">Підказки</h2><button type="button" class="btn btn-sm" data-toast="Додано порожню підказку">+ Підказка</button></div><ul class="items">{hints}</ul></section>
<section class="card stack-sm"><h2 class="label">Файли</h2><ul class="items"><li><span class="accent">{ico("file")}</span><span class="grow">headers.txt</span><span class="xs muted">2 КБ</span><button type="button" class="btn btn-sm btn-danger" data-open="del">Видалити</button></li></ul>
<div class="field"><label for="up">Додати файл</label><input class="input" id="up" type="file"><p class="help">До 25 МБ, не більше 20 файлів на завдання.</p></div></section></div>
<aside class="stack"><section class="card stack-sm"><h2 class="label">Публікація</h2><p{st("draft errors saved", "draft")}>{draft}</p><p{st("published", "draft")}>{pub}</p>
<ul class="items small"><li><span class="ok">✓</span>Назва</li><li><span class="ok">✓</span>Умова</li><li><span class="ok">✓</span>Тема</li><li{st("draft saved published", "draft")}><span class="ok">✓</span>Відповіді на всі питання</li><li{st("errors", "draft")}><span class="err">✕</span>Питання 2 без відповіді</li></ul>
<button type="button" class="btn btn-primary btn-block" data-state="published">Опублікувати</button><button type="button" class="btn btn-block" data-toast="Чернетку збережено">Зберегти</button><a class="btn btn-block" href="task.html">Переглянути як учень</a><button type="button" class="btn btn-danger btn-block" data-open="del">В архів</button></section>
<section class="card"><h2 class="label">Пов’язані статті</h2><label class="check"><input type="checkbox" checked>Що розповідає robots.txt</label><label class="check"><input type="checkbox">HTTP: запит і відповідь</label></section></aside></div>
<dialog id="del" aria-labelledby="del-t"><h2 id="del-t">Прибрати в архів?</h2><p class="muted small">Є розв’язання, тому видалити не можна. Елемент зникне для учнів, нараховані бали залишаться.</p>
<form method="dialog" class="row"><button class="btn btn-danger" data-toast="Переміщено в архів">В архів</button><button type="button" class="btn" data-close>Скасувати</button></form></dialog>"""
    page("admin-task.html", "Адмінка: редагування", shell("a-tasks", body, admin=True), states=[("draft", "чернетка"), ("errors", "помилки"), ("published", "опубліковано")])

    order = '<span class="row"><button type="button" class="btn btn-sm" aria-label="Вище">↑</button><button type="button" class="btn btn-sm" aria-label="Нижче">↓</button></span>'
    topics = [[f"<strong>{n}</strong>", tr, c, s, order] for n, tr, c, s in [("Як працює веб", "⚔ Атака", "3", pub), ("Приховані шляхи", "⚔ Атака", "3", pub), ("Cookie та сесії", "⚔ Атака", "3", pub), ("SQL-ін’єкції", "⚔ Атака", "2", pub), ("Читання логів", "⛨ Захист", "3", pub), ("Закриваємо дірки", "⛨ Захист", "2", draft)]]
    body = f"""<div class="page-head"><h1>Теми</h1><button type="button" class="btn btn-primary" data-open="topic">+ Нова тема</button></div>{admin_table("Теми", ["Тема", "Трек", "Завдань", "Статус", "Порядок"], topics)}
<dialog id="topic" aria-labelledby="topic-t"><h2 id="topic-t">Нова тема</h2><form method="dialog" class="stack"><div class="field"><label for="tn">Назва (UK)</label><input class="input" id="tn"></div><div class="field"><label for="tt">Трек</label><select id="tt"><option>Атака</option><option>Захист</option></select></div><div class="row"><button class="btn btn-primary" data-toast="Тему створено як чернетку">Створити</button><button type="button" class="btn" data-close>Скасувати</button></div></form></dialog>"""
    page("admin-topics.html", "Адмінка: теми", shell("a-topics", body, admin=True), states=())

    body = f"""<div class="page-head"><h1>Статті</h1><button type="button" class="btn btn-primary" data-toast="Нова чернетка">+ Нова стаття</button></div>
<section class="card stack"><div class="row between"><div class="field grow"><label for="an">Назва</label><input class="input" id="an" value="Що розповідає robots.txt"></div><div class="tabs" role="tablist" aria-label="Мова"><button type="button" role="tab" aria-selected="true">UK ✓</button><button type="button" role="tab" aria-selected="false">EN †</button></div></div>
<div class="split"><div class="field"><label for="am">Текст (Markdown)</label><textarea class="mono" id="am" rows="14">Файл `robots.txt` лежить у корені сайту.

## Як виглядає файл
```
User-agent: *
Disallow: /admin/
```</textarea><p class="help">Сирий HTML не виконується. Картинки: PNG, JPEG, GIF, WebP.</p></div>
<div><p class="label">Попередній перегляд</p><div class="preview prose small"><p>Файл <code>robots.txt</code> лежить у корені сайту.</p><h2>Як виглядає файл</h2><pre>User-agent: *
Disallow: /admin/</pre></div></div></div>
<div class="row"><button type="button" class="btn btn-primary" data-toast="Опубліковано">Опублікувати</button><button type="button" class="btn" data-toast="Чернетку збережено">Зберегти чернетку</button><button type="button" class="btn" data-toast="Вибір картинки">Додати картинку</button></div></section>"""
    page("admin-articles.html", "Адмінка: статті", shell("a-articles", body, admin=True), states=())

    def role(sel):
        return '<select aria-label="Роль">' + "".join(f'<option{" selected" if r == sel else ""}>{r}</option>' for r in ("Учень", "Автор", "Адмін")) + "</select>"

    actions = '<span class="row"><button type="button" class="btn btn-sm" data-open="pw">Скинути пароль</button><button type="button" class="btn btn-sm btn-danger" data-open="off">Вимкнути</button></span>'
    users = [[f'<span class="row">{av(n, a)}<strong>{n}</strong></span>', role(r), s, p, actions] for n, a, r, s, p in [
        ("admin", 4, "Адмін", '<span class="chip chip-ok">✓ Активний</span>', "—"), ("iryna", 3, "Автор", '<span class="chip chip-ok">✓ Активний</span>', "—"),
        ("olena", 1, "Учень", '<span class="chip chip-ok">✓ Активний</span>', "240"), ("spam_bot_1", 6, "Учень", '<span class="chip chip-err">⊘ Вимкнений</span>', "0")]]
    body = f"""<div class="page-head"><h1>Користувачі</h1><span class="small muted">42 учні · 1 автор · 1 адмін</span></div>
<p class="alert alert-warn" role="alert"{st("last", "ok")}><span class="warn">!</span><span>Не можна понизити або вимкнути останнього активного адміна.</span></p>
<div class="row"><label class="sr" for="uq">Пошук</label><input class="input grow" id="uq" type="search" placeholder="Нік"></div><p></p>{admin_table("Користувачі", ["Нік", "Роль", "Статус", "Балів", "Дії"], users)}
<dialog id="pw" aria-labelledby="pw-t"><h2 id="pw-t">Тимчасовий пароль для olena</h2><p class="muted small">Показується один раз. Передайте його особисто: при вході доведеться задати новий.</p>
<div class="conn"><code>river-maple-42-tide</code><button type="button" class="btn" data-copy="river-maple-42-tide">Копіювати</button></div><p></p><form method="dialog"><button class="btn btn-primary">Готово</button></form></dialog>
<dialog id="off" aria-labelledby="off-t"><h2 id="off-t">Вимкнути spam_bot_1?</h2><p class="muted small">Сесії завершаться з наступного запиту. Увімкнути назад можна будь-коли.</p><form method="dialog" class="row"><button class="btn btn-danger" data-toast="Користувача вимкнено">Вимкнути</button><button type="button" class="btn" data-close>Скасувати</button></form></dialog>"""
    page("admin-users.html", "Адмінка: користувачі", shell("a-users", body, admin=True), states=[("ok", "список"), ("last", "останній адмін")])

    hard = [["<strong>Підписана cookie</strong> · питання 1", "64", "3", '<progress value="95" max="100">95%</progress>'], ["<strong>Забута резервна копія</strong> · питання 2", "41", "18", '<progress value="70" max="100">70%</progress>'], ["<strong>Підбір пароля в журналі</strong> · питання 1", "22", "15", '<progress value="59" max="100">59%</progress>']]
    log = [["14 груд, 15:02", "admin", "Опублікував завдання «Забута резервна копія»"], ["14 груд, 14:40", "admin", "Скинув пароль користувачу olena"], ["13 груд, 19:11", "iryna", "Створила чернетку «Слід веб-сканера»"]]
    body = f"""<div class="page-head"><h1>Спроби й журнал</h1></div>
<div class="tabs" role="tablist" aria-label="Розділ"><button type="button" role="tab" data-state="hard">Де застрягають</button><button type="button" role="tab" data-state="log">Журнал дій</button></div><p></p>
<div{st("hard", "hard")}><p class="small muted">Частка невірних відповідей за 90 днів. Самі відповіді тут не показуються.</p>{admin_table("Складні питання", ["Питання", "Невірних", "Розв’язали", "Частка невірних"], hard)}</div>
<div{st("log", "hard")}>{admin_table("Журнал", ["Коли", "Хто", "Дія"], log)}</div>"""
    page("admin-attempts.html", "Адмінка: спроби", shell("a-stats", body, admin=True), states=())


# ---------------------------------------------------------------- prototype pages
SCREENS = [("landing.html", "Головна", "/"), ("login.html", "Вхід", "/login"), ("register.html", "Реєстрація", "/register"), ("reset.html", "Забули пароль", "новий екран"),
           ("dashboard.html", "Мій шлях (dashboard)", "/me"), ("track.html", "Трек", "/tracks/{track}"), ("topic.html", "Тема", "/topics/{slug}"),
           ("tasks.html", "Каталог завдань", "/tasks — пропозиція"), ("task.html", "Завдання", "/tasks/{slug}"), ("article.html", "Стаття", "/articles/{slug}"),
           ("leaderboard.html", "Лідерборд", "/leaderboard"), ("profile.html", "Профіль", "/u/{handle}"), ("settings.html", "Налаштування", "/me/settings"),
           ("errors.html", "404, 403, сесія, 500", "усі маршрути"), ("admin-tasks.html", "Адмінка: завдання", "/admin"), ("admin-task.html", "Адмінка: редактор", "/admin"),
           ("admin-topics.html", "Адмінка: теми", "/admin"), ("admin-articles.html", "Адмінка: статті", "/admin"), ("admin-users.html", "Адмінка: люди", "/admin"), ("admin-attempts.html", "Адмінка: спроби й журнал", "/admin")]


def proto_pages():
    links = "".join(f'<li><a class="card card-link" href="{f}"><strong>{n}</strong><br><span class="xs muted mono">{u}</span></a></li>' for f, n, u in SCREENS)
    a = lambda f, t: f'<a href="{f}">{t}</a>'
    flows = [
        ("Новий гість", [a("landing.html", "головна"), a("task.html?state=guest", "перше завдання"), a("register.html", "реєстрація")]),
        ("Реєстрація і вхід", [a("register.html", "форма"), a("register.html?state=taken", "нік зайнятий"), a("login.html", "вхід")]),
        ("Dashboard", [a("dashboard.html?state=new", "новачок"), a("dashboard.html", "з прогресом")]),
        ("Вибір завдання", [a("tasks.html", "каталог"), a("track.html", "або тропа"), a("task.html", "завдання")]),
        ("Вивчення умови", [a("task.html", "завдання"), a("article.html", "стаття"), a("task.html", "назад")]),
        ("Відправка прапора", [a("task.html", "ввести BT{demo}")]),
        ("Результат", [a("task.html?state=correct", "вірно"), a("task.html?state=wrong", "невірно"), a("task.html?state=limit", "ліміт")]),
        ("Підказка", [a("task.html", "кнопка під питаннями")]),
        ("Прогрес", [a("dashboard.html", "мій шлях"), a("track.html", "тропа")]),
        ("Рейтинг і профілі", [a("leaderboard.html", "таблиця"), a("profile.html", "профіль")]),
    ]
    steps = "".join(f"<li><strong>{n}:</strong> " + " → ".join(s) + "</li>" for n, s in flows)
    body = f"""<div class="doc" id="content">{logo()}<h1>Прототип інтерфейсу</h1><p class="muted">Внизу кожного екрана — перемикач станів і теми. Дані демонстраційні.</p>
<p class="row"><a class="btn btn-primary" href="system.html">Дизайн-система</a><a class="btn" href="directions.html">Три напрями кольору</a><a class="btn" href="devices.html">Desktop · Tablet · Mobile</a></p>
<section><h2>Сценарії</h2><ol class="flow">{steps}</ol></section><section><h2>Екрани</h2><ul class="links">{links}</ul></section></div>"""
    page("index.html", "Прототип", body, states=None, css=("assets/proto.css",))

    def skin(cls, name, idea, verdict):
        return (f'<section class="skin {cls}"><h3>{name}</h3><p class="small muted">{idea}</p><div class="card stack"><div class="row between"><strong>Забута резервна копія</strong>{diff(2)}</div>'
                f'{trail("ddnttt", "Приклад тропи")}<p class="input mono muted">BT{{...}}</p><div class="row"><button type="button" class="btn btn-primary">Перевірити</button><a href="#content">Підказка</a></div></div><p class="small">{verdict}</p></section>')

    body = f"""<div class="doc" id="content">{logo()}<h1>Три напрями кольору</h1><p class="muted">Темний варіант кожного. Компоненти однакові, змінюються тільки токени.</p><div class="skins">
{skin("skin-ember", "A. Графіт і жар", "Нейтральний графіт, помаранчевий слід, блакитний захист.", "<strong>Рекомендую.</strong> Теплий акцент видно одразу, він не плутається із зеленим «вірно» й червоним «помилка», і його немає в жодного з чотирьох референсів.")}
{skin("skin-navy", "B. Ніч і барвінок", "Глибокий синій, спокійний фіолетовий акцент.", "Приємний для довгого читання, але схожий на звичайний SaaS: характеру мало, а темно-синій уже займає HTB Academy.")}
{skin("skin-lime", "C. Мох і лайм", "Чорно-зелений, яскравий лайм.", "Читається як «хакерське», проте повторює Hack The Box і TryHackMe, а акцент конкурує зі статусом «вірно».")}
</div></div>"""
    page("directions.html", "Напрями", body, states=(), css=("assets/proto.css",))

    sw = "".join(f'<div class="swatch"><i class="c-{c}"></i><p><strong>--{v}</strong><br>{t}</p></div>' for c, v, t in [
        ("bg", "bg", "фон"), ("s1", "s1", "картка"), ("s2", "s2", "вторинна поверхня"), ("sunk", "sunk", "поле коду"), ("line", "line", "роздільник"), ("edge", "edge", "межа керування"),
        ("text", "text", "текст"), ("muted", "muted", "другорядний"), ("accent", "accent", "дія, атака"), ("defence", "defence", "захист"), ("ok", "ok", "вірно"), ("warn", "warn", "увага"), ("err", "err", "помилка"),
        ("easy", "easy", "легке"), ("medium", "medium", "середнє"), ("hard", "hard", "складне")])
    types = "".join(f'<div><span>{k}</span><p class="fs-{c}">{t}</p></div>' for c, k, t in [
        ("4xl", "48 · Unbounded", "Тропа"), ("3xl", "36 · Unbounded", "Чорний слід"), ("2xl", "28 · Plex 600", "Забута резервна копія"), ("xl", "22 · Plex 600", "Розділ сторінки"),
        ("lg", "18 · Plex", "Вступний абзац сторінки"), ("md", "16 · Plex", "Основний текст умови, читається довго."), ("sm", "14 · Plex", "Підписи, таблиці, кнопки"), ("xs", "12 · Plex", "Мета-інформація"), ("mono", "16 · JetBrains Mono", "BT{r0b0ts_4re_n0t_4_l0ck}")])
    space = "".join(f'<div><span>--sp-{i} · {v}px</span><p class="bar w{i}"></p></div>' for i, v in enumerate((4, 8, 12, 16, 24, 32, 48, 64), 1))
    buttons = "".join(f'<div class="row"><span class="small muted grow">{n}</span><button type="button" class="btn btn-primary{c}"{a}>Перевірити</button><button type="button" class="btn{c}"{a}>Копіювати</button></div>' for n, c, a in [
        ("Default", "", ""), ("Hover", " is-hover", ""), ("Active", " is-active", ""), ("Focus", " is-focus", ""), ("Disabled", "", " disabled"), ("Loading", "", ' aria-busy="true" disabled')])
    icons = "".join(f'<span class="chip">{ico(k)}{k}</span>' for k in ICONS)
    body = f"""<div class="doc" id="content">{logo()}<h1>Дизайн-система</h1><p class="muted">Один файл <code>assets/bt.css</code>. Без вбудованих стилів — сумісно зі строгим CSP.</p>
<section><h2>Фірмовий стиль</h2><p>Ідея — <strong>слід на чорній тропі</strong>: шлях зі станціями показує, де ви і куди далі. Він є в логотипі, на треку, на головній і в прогресі. Інших прикрас немає: ні «матриці», ні фальшивих терміналів. Моноширинний шрифт — лише там, де справді код, адреса чи прапор.</p></section>
<section><h2>Кольорові токени</h2><div class="swatches">{sw}</div></section>
<section><h2>Типографіка</h2><div class="scale">{types}</div></section>
<section><h2>Відступи й сітка</h2><div class="scale">{space}</div><p class="small muted">Контент до 1200px. Desktop: бічна панель 232px. Tablet (&lt;1080px): рейка 84px, одна колонка. Mobile (&lt;720px): нижня навігація, таблиці стають картками.</p></section>
<section><h2>Радіуси й тіні</h2><div class="row"><div class="box rad-ctl">8 · поля</div><div class="box rad-card">12 · картки</div><div class="box rad-pill">999 · бейджі</div><div class="box rad-card sh">тінь: тільки<br>над сторінкою</div></div></section>
<section><h2>Кнопки</h2><div class="card stack-sm">{buttons}<div class="row"><button type="button" class="btn btn-danger">В архів</button><button type="button" class="btn btn-ghost">Другорядна</button><button type="button" class="btn btn-sm">Мала</button></div></div></section>
<section><h2>Поля</h2><div class="grid-3"><div class="field"><label for="s1">Звичайне</label><input class="input" id="s1" placeholder="Нік"><p class="help">Вимоги видно до відправки</p></div><div class="field"><label for="s2">Помилка</label><input class="input" id="s2" value="ab" aria-invalid="true"><p class="error">✕ Щонайменше 3 символи</p></div><div class="field"><label for="s3">Вимкнене</label><input class="input" id="s3" value="olena" disabled></div></div></section>
<section><h2>Бейджі, складність, прогрес</h2><div class="row">{diff(1)}{diff(2)}{diff(3)}{status_chip("new")}{status_chip("started")}{status_chip("done")}<span class="chip chip-warn">✎ Чернетка</span><span class="chip chip-err">⊘ Вимкнений</span></div><p></p>{trail("ddddnttt", "Приклад")}<p></p><progress value="4" max="11">4 з 11</progress></section>
<section><h2>Сповіщення й вікна</h2><div class="stack-sm"><p class="alert"><span>i</span><span>Інформація</span></p><p class="alert alert-ok"><span class="ok">✓</span><span>Успіх</span></p><p class="alert alert-warn"><span class="warn">!</span><span>Увага</span></p><p class="alert alert-err"><span class="err">✕</span><span>Помилка</span></p>
<p class="row"><button type="button" class="btn" data-toast="Збережено">Показати toast</button><button type="button" class="btn" data-open="m">Показати вікно</button></p></div></section>
<section><h2>Порожньо й завантаження</h2><div class="grid-2"><div class="empty">{ico("search")}<h3>Нічого не знайдено</h3><p>Кожен порожній стан каже, що робити далі.</p><button type="button" class="btn">Скинути</button></div><div class="card stack"><span class="skeleton sk-third"></span><span class="skeleton sk-lg"></span><span class="skeleton"></span><span class="skeleton sk-half"></span></div></div></section>
<section><h2>Іконки</h2><p class="small muted">Лінійні, 24px, товщина 1.8, колір тексту. Статус ніколи не передається самим кольором: є значок і слово.</p><div class="row">{icons}</div></section>
<p class="small muted">Картки, таблиці та навігація — на екранах: <a href="tasks.html">каталог</a>, <a href="leaderboard.html">таблиця</a>, <a href="dashboard.html">навігація</a>.</p></div>
<dialog id="m" aria-labelledby="m-t"><h2 id="m-t">Підтвердження</h2><p class="muted small">Вікна — лише для незворотних дій і одноразових секретів.</p><form method="dialog"><button class="btn btn-primary">Зрозуміло</button></form></dialog>"""
    page("system.html", "Дизайн-система", body, states=(), css=("assets/proto.css",))

    opts = "".join(f'<option value="{f}">{n}</option>' for f, n, _ in SCREENS)
    frames = "".join(f'<figure class="device {c}"><figcaption>{t}</figcaption><div class="screen"><iframe title="{t}"></iframe></div></figure>' for c, t in [("d-desk", "Desktop · 1280"), ("d-tab", "Tablet · 768"), ("d-mob", "Mobile · 375")])
    body = f"""<div class="doc" id="content">{logo()}<h1>Три ширини поруч</h1><div class="field"><label for="page">Екран</label><select id="page">{opts}</select></div></div><div class="devices">{frames}</div>"""
    page("devices.html", "Пристрої", body, states=None, css=("assets/proto.css",), scripts=("assets/bt.js", "assets/devices.js"))


for build in (landing, auth, dashboard, catalog, track, article, task, board, profile, errors, admin, proto_pages):
    build()
print("pages:", len(list(OUT.glob("*.html"))))
