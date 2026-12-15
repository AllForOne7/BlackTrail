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
			"task.toanswer":       "До відповіді",
			"task.progress":       "▶ %d з %d питань",
			"task.fallback":       "Для цієї мови немає перекладу, частину тексту показано іншою мовою.",
			"task.steps":          "Кроки",
			"task.neighbours":     "Сусідні завдання",
			"task.guest.title":    "Щоб відповісти, увійдіть",
			"task.guest.text":     "Підключення, підказки й перевірка відповідей доступні після входу. Після нього ви повернетесь сюди.",
			"task.guest.register": "Реєстрація",
			"task.answers":        "Відповіді",
			"task.noquestions":    "У цього завдання ще немає питань.",
			"task.question":       "Питання %d",
			"task.answer.label":   "Відповідь на питання %d",
			"task.format":         "Формат: %s. Регістр важливий.",
			"task.check":          "Перевірити",
			"task.checking":       "Зачекайте…",
			"task.solved":         "Зараховано: %s",
			"task.v.correct":      "Зараховано: +%s.",
			"task.v.passed":       "Завдання пройдено.",
			"task.v.wrong":        "Не та відповідь. Бали не знімаються, спробуйте ще раз.",
			"task.v.already":      "Це питання вже розв’язане %s. Повторні відповіді балів не додають.",
			"task.v.empty":        "Введіть відповідь.",
			"task.v.long":         "Відповідь задовга: до 512 байтів.",
			"task.v.limited":      "Забагато спроб. Наступна через %d с.",
			"task.next":           "Далі: %s →",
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
			"task.toanswer":       "To the answers",
			"task.progress":       "▶ %d of %d questions",
			"task.fallback":       "There is no translation for this language, part of the text is shown in another one.",
			"task.steps":          "Steps",
			"task.neighbours":     "Neighbouring tasks",
			"task.guest.title":    "Sign in to answer",
			"task.guest.text":     "The connection details, hints and answer checking are available after signing in. You will come back here.",
			"task.guest.register": "Create an account",
			"task.answers":        "Answers",
			"task.noquestions":    "This task has no questions yet.",
			"task.question":       "Question %d",
			"task.answer.label":   "Answer to question %d",
			"task.format":         "Format: %s. The case matters.",
			"task.check":          "Check",
			"task.checking":       "Wait…",
			"task.solved":         "Solved: %s",
			"task.v.correct":      "Correct: +%s.",
			"task.v.passed":       "Task passed.",
			"task.v.wrong":        "Not the answer. No points are taken off, try again.",
			"task.v.already":      "You solved this question on %s. Sending it again gives no points.",
			"task.v.empty":        "Enter an answer.",
			"task.v.long":         "The answer is too long: 512 bytes at most.",
			"task.v.limited":      "Too many tries. The next one in %d s.",
			"task.next":           "Next: %s →",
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
