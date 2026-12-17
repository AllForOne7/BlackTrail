package views

import "fmt"

// Points writes a number of points with the right word: 1 бал, 2 бали, 5 балів.
func (p Page) Points(n int) string {
	if p.Lang == "en" {
		if n == 1 {
			return "1 point"
		}
		return fmt.Sprintf("%d points", n)
	}
	last, two := n%10, n%100
	switch {
	case last == 1 && two != 11:
		return fmt.Sprintf("%d бал", n)
	case last >= 2 && last <= 4 && (two < 12 || two > 14):
		return fmt.Sprintf("%d бали", n)
	}
	return fmt.Sprintf("%d балів", n)
}

func init() {
	for lang, texts := range map[string]map[string]string{
		"uk": {
			"task.diff.1":         "Легке",
			"task.diff.2":         "Середнє",
			"task.diff.3":         "Складне",
			"task.passed":         "Пройдено",
			"task.progress":       "▶ %d з %d питань",
			"task.fallback":       "Для цієї мови немає перекладу, частину тексту показано іншою мовою.",
			"task.steps":          "Кроки",
			"task.neighbours":     "Сусідні завдання",
			"task.prev":           "Попереднє завдання: %s",
			"task.next":           "Наступне завдання: %s",
			"task.guest.title":    "Щоб відповісти, увійдіть",
			"task.guest.text":     "Підключення, підказки й перевірка відповідей доступні після входу. Після нього ви повернетесь сюди.",
			"task.guest.register": "Реєстрація",
			"task.answers":        "Відповіді",
			"task.question":       "Питання %d",
			"task.answer.label":   "Відповідь на питання %d",
			"task.format":         "Формат: %s",
			"task.check":          "Відправити",
			"task.checking":       "Зачекайте…",
			"task.solved":         "Зараховано: %s",
			"task.v.correct":      "Зараховано: +%s.",
			"task.v.passed":       "Завдання пройдено.",
			"task.v.wrong":        "Не та відповідь. Бали не знімаються, спробуйте ще раз.",
			"task.v.already":      "Це питання вже розв’язане %s. Повторні відповіді балів не додають.",
			"task.v.empty":        "Введіть відповідь.",
			"task.v.long":         "Відповідь задовга: до 512 байтів.",
			"task.v.limited":      "Забагато спроб. Наступна через %d с.",
			"task.conn":           "Підключення",
			"task.conn.copy":      "Копіювати",
			"task.conn.copied":    "Скопійовано",
			"task.hints":          "Підказки · безкоштовні, по одній",
			"task.hint.n":         "Підказка %d",
			"task.hint.open":      "Відкрити підказку (залишилось %d)",
			"task.hints.all":      "Усі підказки відкрито.",
		},
		"en": {
			"task.diff.1":         "Easy",
			"task.diff.2":         "Medium",
			"task.diff.3":         "Hard",
			"task.passed":         "Passed",
			"task.progress":       "▶ %d of %d questions",
			"task.fallback":       "There is no translation for this language, part of the text is shown in another one.",
			"task.steps":          "Steps",
			"task.neighbours":     "Neighbouring tasks",
			"task.prev":           "Previous task: %s",
			"task.next":           "Next task: %s",
			"task.guest.title":    "Sign in to answer",
			"task.guest.text":     "The connection details, hints and answer checking are available after signing in. You will come back here.",
			"task.guest.register": "Create an account",
			"task.answers":        "Answers",
			"task.question":       "Question %d",
			"task.answer.label":   "Answer to question %d",
			"task.format":         "Format: %s",
			"task.check":          "Submit",
			"task.checking":       "Wait…",
			"task.solved":         "Solved: %s",
			"task.v.correct":      "Correct: +%s.",
			"task.v.passed":       "Task passed.",
			"task.v.wrong":        "Not the answer. No points are taken off, try again.",
			"task.v.already":      "You solved this question on %s. Sending it again gives no points.",
			"task.v.empty":        "Enter an answer.",
			"task.v.long":         "The answer is too long: 512 bytes at most.",
			"task.v.limited":      "Too many tries. The next one in %d s.",
			"task.conn":           "Connection",
			"task.conn.copy":      "Copy",
			"task.conn.copied":    "Copied",
			"task.hints":          "Hints · free, one at a time",
			"task.hint.n":         "Hint %d",
			"task.hint.open":      "Open a hint (%d left)",
			"task.hints.all":      "All hints are open.",
		},
	} {
		for k, v := range texts {
			Texts[lang][k] = v
		}
	}
}

func fmtInt(n int) string { return fmt.Sprintf("%d", n) }
func itoa(n int) string   { return fmt.Sprintf("%d", n) }

func init() {
	for lang, texts := range map[string]map[string]string{
		"uk": {
			"nav.tasks":              "Завдання",
			"nav.main":               "Головна навігація",
			"catalog.title":          "Завдання",
			"catalog.shown":          "Показано %d з %d",
			"catalog.filters":        "Фільтри",
			"catalog.search":         "Пошук",
			"catalog.search.ph":      "Назва або тема",
			"catalog.sort":           "Сортування",
			"catalog.sort.path":      "За порядком тропи",
			"catalog.sort.easy":      "Спочатку легкі",
			"catalog.sort.points":    "Більше балів",
			"catalog.track":          "Трек",
			"catalog.diff":           "Складність",
			"catalog.status":         "Статус",
			"catalog.status.new":     "Нові",
			"catalog.status.started": "Розпочаті",
			"catalog.status.done":    "Пройдені",
			"catalog.card.new":       "Нове",
			"catalog.card.started":   "Розпочато",
			"catalog.card.done":      "Пройдено",
			"catalog.topic":          "Тема",
			"catalog.topic.all":      "Усі теми",
			"catalog.apply":          "Застосувати",
			"catalog.reset":          "Скинути фільтри",
			"catalog.none.title":     "Нічого не знайдено",
			"catalog.none.text":      "Приберіть частину фільтрів або змініть запит.",
			"catalog.empty.title":    "Завдань ще немає",
			"catalog.empty.text":     "Автори їх готують. Заходьте пізніше.",
			"task.fallback.short":    "Немає перекладу, показано іншу мову.",
			"home.tasks":             "До завдань",
			"home.continue":          "Продовжити",
			"home.next":              "Наступне завдання",
			"home.continue.go":       "Відкрити завдання",
		},
		"en": {
			"nav.tasks":              "Tasks",
			"nav.main":               "Main navigation",
			"catalog.title":          "Tasks",
			"catalog.shown":          "Showing %d of %d",
			"catalog.filters":        "Filters",
			"catalog.search":         "Search",
			"catalog.search.ph":      "Title or topic",
			"catalog.sort":           "Sort by",
			"catalog.sort.path":      "Order of the trail",
			"catalog.sort.easy":      "Easy first",
			"catalog.sort.points":    "Most points",
			"catalog.track":          "Track",
			"catalog.diff":           "Difficulty",
			"catalog.status":         "Status",
			"catalog.status.new":     "New",
			"catalog.status.started": "Started",
			"catalog.status.done":    "Passed",
			"catalog.card.new":       "New",
			"catalog.card.started":   "Started",
			"catalog.card.done":      "Passed",
			"catalog.topic":          "Topic",
			"catalog.topic.all":      "All topics",
			"catalog.apply":          "Apply",
			"catalog.reset":          "Clear filters",
			"catalog.none.title":     "Nothing found",
			"catalog.none.text":      "Remove some filters or change the search.",
			"catalog.empty.title":    "No tasks yet",
			"catalog.empty.text":     "The authors are preparing them. Come back later.",
			"task.fallback.short":    "No translation, shown in another language.",
			"home.tasks":             "Go to the tasks",
			"home.continue":          "Continue",
			"home.next":              "Next task",
			"home.continue.go":       "Open the task",
		},
	} {
		for k, v := range texts {
			Texts[lang][k] = v
		}
	}
}

// Size writes a size in bytes in the unit that fits: 512 B, 2 КБ, 1.5 МБ.
func (p Page) Size(n int64) string {
	kb, mb, b := "КБ", "МБ", "Б"
	if p.Lang == "en" {
		kb, mb, b = "KB", "MB", "B"
	}
	switch {
	case n < 1024:
		return fmt.Sprintf("%d %s", n, b)
	case n < 1024*1024:
		return fmt.Sprintf("%d %s", (n+1023)/1024, kb)
	}
	return fmt.Sprintf("%.1f %s", float64(n)/(1024*1024), mb)
}

func init() {
	for lang, texts := range map[string]map[string]string{
		"uk": {
			"task.readfirst":   "Спочатку прочитайте:",
			"task.minutes":     "%d хв",
			"task.files":       "Файли",
			"article.minutes":  "%d хв читання",
			"article.contents": "Зміст",
			"article.practice": "Спробуйте на практиці",
		},
		"en": {
			"task.readfirst":   "Read first:",
			"task.minutes":     "%d min",
			"task.files":       "Files",
			"article.minutes":  "%d min read",
			"article.contents": "Contents",
			"article.practice": "Try it in practice",
		},
	} {
		for k, v := range texts {
			Texts[lang][k] = v
		}
	}
}

func init() {
	for lang, texts := range map[string]map[string]string{
		"uk": {
			"track.eyebrow":         "Трек",
			"track.attack.heading":  "Атака: знайди слабке місце",
			"track.defence.heading": "Захист: помічай і зупиняй",
			"track.progress":        "Пройдено %d з %d завдань",
			"track.topic.count":     "%d з %d",
			"track.free":            "Теми не замикаються: можна почати з будь-якої.",
			"track.empty.title":     "Тут поки порожньо",
			"track.empty.text":      "Теми цього треку ще готуються.",
			"topic.progress":        "%d з %d пройдено",
			"topic.tasks":           "Завдання",
			"topic.tasks.empty":     "У цій темі ще немає завдань.",
			"topic.read":            "Прочитати",
			"topic.read.empty":      "У цій темі ще немає статей.",
			"topic.article":         "стаття",
			"home.track.open":       "Відкрити трек",
		},
		"en": {
			"track.eyebrow":         "Track",
			"track.attack.heading":  "Attack: find the weak spot",
			"track.defence.heading": "Defence: notice and stop",
			"track.progress":        "Passed %d of %d tasks",
			"track.topic.count":     "%d of %d",
			"track.free":            "Topics are not locked: start with any of them.",
			"track.empty.title":     "Nothing here yet",
			"track.empty.text":      "The topics of this track are still being prepared.",
			"topic.progress":        "%d of %d passed",
			"topic.tasks":           "Tasks",
			"topic.tasks.empty":     "This topic has no tasks yet.",
			"topic.read":            "Read",
			"topic.read.empty":      "This topic has no articles yet.",
			"topic.article":         "article",
			"home.track.open":       "Open the track",
		},
	} {
		for k, v := range texts {
			Texts[lang][k] = v
		}
	}
}
