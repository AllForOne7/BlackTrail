// Package views holds the templates and their texts.
package views

// Page is the data every page shares.
type Page struct {
	Lang  string // "en" or "uk"
	Theme string // "light", "dark" or empty for the system setting
	Path  string // current path, to come back after changing preferences
}

// T returns the text for key in the language of the page. A missing key shows
// up as the key itself, and the tests make sure there is none.
func (p Page) T(key string) string {
	if text, ok := Texts[p.Lang][key]; ok {
		return text
	}
	return key
}

// OtherLang is the language the switch offers.
func (p Page) OtherLang() string {
	if p.Lang == "uk" {
		return "en"
	}
	return "uk"
}

// NextTheme is the theme the switch offers: system, then light, then dark.
func (p Page) NextTheme() string {
	switch p.Theme {
	case "":
		return "light"
	case "light":
		return "dark"
	default:
		return "system"
	}
}

// Texts are the interface strings by language and key.
var Texts = map[string]map[string]string{
	"uk": {
		"skip":                "До змісту",
		"nav.home":            "Головна",
		"lang.switch":         "English",
		"theme.light":         "Світла тема",
		"theme.dark":          "Темна тема",
		"theme.system":        "Тема системи",
		"home.title":          "Навчальна CTF-платформа",
		"home.eyebrow":        "Практична кібербезпека",
		"home.heading":        "Пройдіть тропу від першого запиту до знайденої вразливості",
		"home.lead":           "Коротка стаття, завдання, прапор і наступний крок. Два треки: атака і захист.",
		"home.soon":           "Платформа будується: реєстрація та завдання з’являться в наступних версіях.",
		"track.attack":        "Атака",
		"track.attack.text":   "Знайти слабке місце: від HTTP до ін’єкцій.",
		"track.defence":       "Захист",
		"track.defence.text":  "Помітити напад і закрити дірку.",
		"footer":              "Навчайтеся тільки на власних системах і навчальних стендах.",
		"error.missing.title": "Тут нічого немає",
		"error.missing.text":  "Сторінку видалено, перенесено або ще не опубліковано.",
		"error.method.title":  "Так не можна",
		"error.method.text":   "Ця адреса не приймає такий запит.",
		"error.origin.title":  "Запит відхилено",
		"error.origin.text":   "Він прийшов з іншого сайту. Відкрийте сторінку тут і повторіть.",
		"error.server.title":  "Щось зламалося в нас",
		"error.server.text":   "Це помилка з нашого боку. Код запиту:",
		"error.back":          "На головну",
	},
	"en": {
		"skip":                "Skip to content",
		"nav.home":            "Home",
		"lang.switch":         "Українська",
		"theme.light":         "Light theme",
		"theme.dark":          "Dark theme",
		"theme.system":        "System theme",
		"home.title":          "Learning CTF platform",
		"home.eyebrow":        "Hands-on cyber security",
		"home.heading":        "Walk the trail from your first request to a found vulnerability",
		"home.lead":           "A short article, a task, a flag and the next step. Two tracks: attack and defence.",
		"home.soon":           "The platform is being built: accounts and tasks arrive in the next versions.",
		"track.attack":        "Attack",
		"track.attack.text":   "Find the weak spot: from HTTP to injections.",
		"track.defence":       "Defence",
		"track.defence.text":  "Notice the attack and close the hole.",
		"footer":              "Practise only on your own systems and training targets.",
		"error.missing.title": "Nothing here",
		"error.missing.text":  "The page was removed, moved or is not published yet.",
		"error.method.title":  "Not allowed",
		"error.method.text":   "This address does not accept such a request.",
		"error.origin.title":  "Request refused",
		"error.origin.text":   "It came from another site. Open the page here and try again.",
		"error.server.title":  "Something broke on our side",
		"error.server.text":   "This is our mistake. Request code:",
		"error.back":          "To the home page",
	},
}
