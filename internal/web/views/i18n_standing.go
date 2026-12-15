package views

// Texts of the leaderboard, the public profile and the cabinet. Both languages carry the same keys.
func init() {
	for lang, texts := range map[string]map[string]string{
		"uk": {
			"nav.board":           "Рейтинг",
			"board.title":         "Рейтинг",
			"board.eyebrow":       "Найкращі учні",
			"board.rank":          "Місце",
			"board.student":       "Учень",
			"board.points":        "Балів",
			"board.solved":        "Розв’язано",
			"board.you":           "ви",
			"board.note":          "Показано до %d учнів. Враховуються лише учні. За однакових балів вище той, хто набрав їх раніше.",
			"board.empty.title":   "Рейтинг поки порожній",
			"board.empty.text":    "Він з’явиться, щойно хтось розв’яже перше питання.",
			"board.empty.go":      "До завдань",
			"profile.joined":      "З нами від %s",
			"profile.rank":        "Місце в рейтингу",
			"profile.unranked":    "Місце в рейтингу з’явиться після першого розв’язаного питання.",
			"profile.progress":    "Прогрес",
			"profile.continue":    "Продовжити",
			"profile.finished":    "Пройдені теми",
			"profile.recent":      "Останні розв’язання",
			"profile.recent.none": "Поки що нічого не розв’язано.",
			"profile.start":       "Почати з завдань",
			"profile.points":      "+%d б.",
			"me.public":           "Публічний профіль",
		},
		"en": {
			"nav.board":           "Leaderboard",
			"board.title":         "Leaderboard",
			"board.eyebrow":       "Top students",
			"board.rank":          "Place",
			"board.student":       "Student",
			"board.points":        "Points",
			"board.solved":        "Solved",
			"board.you":           "you",
			"board.note":          "Shows up to %d students. Only students are ranked. With equal points, whoever got them first is higher.",
			"board.empty.title":   "The leaderboard is empty",
			"board.empty.text":    "It fills up as soon as someone solves the first question.",
			"board.empty.go":      "Go to the tasks",
			"profile.joined":      "Member since %s",
			"profile.rank":        "Leaderboard place",
			"profile.unranked":    "Your place appears after your first solved question.",
			"profile.progress":    "Progress",
			"profile.continue":    "Continue",
			"profile.finished":    "Finished topics",
			"profile.recent":      "Recently solved",
			"profile.recent.none": "Nothing solved yet.",
			"profile.start":       "Start with the tasks",
			"profile.points":      "+%d pts",
			"me.public":           "Public profile",
		},
	} {
		for k, v := range texts {
			Texts[lang][k] = v
		}
	}
}
