// Package views holds the templates and their texts.
package views

import (
	"fmt"
	"net/url"
	"strings"
)

// User is the signed-in person as the header shows them.
type User struct {
	Handle string
	Role   string
}

// Page is the data every page shares.
type Page struct {
	Lang  string // "en" or "uk"
	Theme string // "light", "dark" or empty for the system setting
	Path  string // current address, to come back after changing preferences
	User  *User  // nil for a guest
	// Version gives the version of a static file for its address; nil in tests.
	Version func(name string) string
}

// Asset is the address of a static file. It carries the version of the file, so
// that a changed file is fetched again and an unchanged one is kept.
func (p Page) Asset(name string) string {
	if p.Version != nil {
		if v := p.Version(name); v != "" {
			return "/static/" + name + "?v=" + v
		}
	}
	return "/static/" + name
}

// AuthForm is what the sign-up and sign-in forms show. Texts are keys, and the
// password is never part of it: it is not sent back to the browser.
type AuthForm struct {
	Next   string
	Handle string
	// Remember keeps the checkbox ticked when the form comes back with an error.
	Remember bool
	Errors   map[string]string // field name to text key
	Banner   string            // text key of the message above the form
	Kind     string            // "err", "warn" or "ok"
	Seconds  int               // for the rate limit message
	// Sign-up: closed altogether, or open to those who know the group code.
	Closed   bool
	NeedCode bool
}

// T returns the text for key in the language of the page. A missing key shows
// up as the key itself, and the tests make sure there is none.
func (p Page) T(key string) string {
	if text, ok := Texts[p.Lang][key]; ok {
		return text
	}
	return key
}

// Has tells whether there is a text for key in the language of the page.
func (p Page) Has(key string) bool {
	_, ok := Texts[p.Lang][key]
	return ok
}

// Tf is T with the values filled in.
func (p Page) Tf(key string, args ...any) string { return fmt.Sprintf(p.T(key), args...) }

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
		"skip":                    "До змісту",
		"nav.home":                "Головна",
		"lang.switch":             "English",
		"theme.light":             "Світла тема",
		"theme.dark":              "Темна тема",
		"theme.system":            "Тема системи",
		"home.title":              "Навчальна CTF-платформа",
		"home.eyebrow":            "Практична кібербезпека",
		"home.heading":            "Пройдіть тропу від першого запиту до знайденої вразливості",
		"home.lead":               "Коротка стаття, завдання, прапор і наступний крок. Два треки: атака і захист.",
		"track.attack":            "Атака",
		"track.attack.text":       "Знайти слабке місце: від HTTP до ін’єкцій.",
		"track.defence":           "Захист",
		"track.defence.text":      "Помітити напад і закрити дірку.",
		"footer":                  "Навчайтеся тільки на власних системах і навчальних стендах.",
		"error.missing.title":     "Тут нічого немає",
		"error.missing.text":      "Сторінку видалено, перенесено або ще не опубліковано.",
		"error.method.title":      "Так не можна",
		"error.method.text":       "Ця адреса не приймає такий запит.",
		"error.origin.title":      "Запит відхилено",
		"error.origin.text":       "Він прийшов з іншого сайту. Відкрийте сторінку тут і повторіть.",
		"error.server.title":      "Щось зламалося в нас",
		"error.server.text":       "Це помилка з нашого боку. Код запиту:",
		"error.back":              "На головну",
		"err.password.common":     "Цей пароль занадто простий: його перебирають першим. Придумайте довшу фразу",
		"err.password.unchanged":  "Новий пароль має відрізнятися від поточного",
		"err.password.wrong":      "Поточний пароль невірний",
		"err.about.long":          "Не більше 300 символів",
		"err.about.chars":         "Опис містить недопустимі символи",
		"settings.title":          "Налаштування",
		"err.invalid":             "Недопустиме значення",
		"auth.required.password":  "Введіть пароль",
		"settings.lang":           "Мова інтерфейсу",
		"settings.theme":          "Тема",
		"settings.auto":           "Як у браузері чи системі",
		"settings.about":          "Про себе",
		"settings.about.help":     "До 300 символів. Це побачать усі на вашому публічному профілі.",
		"settings.save":           "Зберегти",
		"settings.busy":           "Зберігаємо…",
		"settings.saved":          "Збережено.",
		"settings.password":       "Змінити пароль",
		"password.title":          "Зміна пароля",
		"password.current":        "Поточний пароль",
		"password.new":            "Новий пароль",
		"password.submit":         "Змінити пароль",
		"password.busy":           "Змінюємо…",
		"password.back":           "До налаштувань",
		"password.forced":         "Адміністратор видав вам тимчасовий пароль. Задайте свій, щоб продовжити.",
		"password.changed":        "Пароль змінено. На інших пристроях вас вилогінено.",
		"password.conflict":       "Пароль змінили в іншому місці. Спробуйте ще раз.",
		"nav.settings":            "Налаштування",
		"nav.login":               "Увійти",
		"forgot.title":            "Відновлення пароля",
		"forgot.text":             "Ми не зберігаємо email, тому надіслати посилання не можемо. Напишіть адміністратору платформи: він видасть тимчасовий пароль, який потрібно буде змінити після входу.",
		"nav.logout":              "Вийти",
		"nav.account":             "Мій кабінет",
		"auth.handle":             "Логін",
		"auth.handle.help":        "3–32 символи: латиниця, цифри, _ . -  Логін бачать усі, змінити його самому не можна.",
		"auth.password":           "Пароль",
		"auth.password.help":      "Щонайменше 8 символів.",
		"auth.remember":           "Запам’ятати мене",
		"auth.password2":          "Пароль ще раз",
		"auth.code":               "Код групи",
		"auth.code.help":          "Код повідомляє викладач.",
		"err.code.wrong":          "Код групи не підходить",
		"err.password.mismatch":   "Паролі не збігаються",
		"password.new2":           "Новий пароль ще раз",
		"register.closed":         "Реєстрацію закрито: обліковий запис видає викладач.",
		"auth.remember.help":      "Лише для учнів: автори й адміністратори входять заново після закриття браузера.",
		"auth.required":           "Введіть логін і пароль",
		"err.handle.invalid":      "Логін: 3–32 символи — латиниця, цифри, _ . -",
		"err.handle.taken":        "Цей логін недоступний, оберіть інший",
		"err.password.short":      "Щонайменше 8 символів",
		"err.password.long":       "Не більше 128 символів",
		"err.password.chars":      "Пароль містить недопустимі символи",
		"err.password.same":       "Пароль не повинен збігатися з логіном",
		"register.title":          "Реєстрація",
		"register.lead":           "Тільки логін і пароль. Email не питаємо.",
		"register.submit":         "Створити акаунт",
		"register.busy":           "Створюємо…",
		"register.have":           "Вже є акаунт?",
		"login.title":             "Вхід",
		"login.lead":              "Після входу повернетесь туди, звідки прийшли.",
		"login.submit":            "Увійти",
		"login.busy":              "Перевіряємо…",
		"login.wrong":             "Невірний логін або пароль.",
		"login.expired":           "Сесію завершено. Увійдіть знову.",
		"login.forgot":            "Забули пароль?",
		"login.create":            "Створити акаунт",
		"banner.limit":            "Забагато спроб. Спробуйте знову через %d с.",
		"banner.busy":             "Сервер зараз зайнятий. Спробуйте за кілька секунд.",
		"me.title":                "Мій кабінет",
		"role.student":            "учень",
		"role.author":             "автор",
		"role.admin":              "адміністратор",
		"error.forbidden.title":   "Немає доступу",
		"error.forbidden.text":    "Для цієї сторінки потрібна інша роль.",
		"error.unavailable.title": "Сервіс тимчасово недоступний",
		"error.unavailable.text":  "Не вдалося перевірити вхід. Спробуйте за хвилину.",
		"error.mustchange.title":  "Потрібна зміна пароля",
		"error.mustchange.text":   "Адміністратор видав вам тимчасовий пароль. Задайте свій пароль, щоб користуватися сайтом.",
	},
	"en": {
		"skip":                    "Skip to content",
		"nav.home":                "Home",
		"lang.switch":             "Українська",
		"theme.light":             "Light theme",
		"theme.dark":              "Dark theme",
		"theme.system":            "System theme",
		"home.title":              "Learning CTF platform",
		"home.eyebrow":            "Hands-on cyber security",
		"home.heading":            "Walk the trail from your first request to a found vulnerability",
		"home.lead":               "A short article, a task, a flag and the next step. Two tracks: attack and defence.",
		"track.attack":            "Attack",
		"track.attack.text":       "Find the weak spot: from HTTP to injections.",
		"track.defence":           "Defence",
		"track.defence.text":      "Notice the attack and close the hole.",
		"footer":                  "Practise only on your own systems and training targets.",
		"error.missing.title":     "Nothing here",
		"error.missing.text":      "The page was removed, moved or is not published yet.",
		"error.method.title":      "Not allowed",
		"error.method.text":       "This address does not accept such a request.",
		"error.origin.title":      "Request refused",
		"error.origin.text":       "It came from another site. Open the page here and try again.",
		"error.server.title":      "Something broke on our side",
		"error.server.text":       "This is our mistake. Request code:",
		"error.back":              "To the home page",
		"err.password.common":     "This password is too common: it is the first thing that gets tried. Use a longer phrase",
		"err.password.unchanged":  "The new password must differ from the current one",
		"err.password.wrong":      "The current password is wrong",
		"err.about.long":          "No more than 300 characters",
		"err.about.chars":         "The description has characters that are not allowed",
		"settings.title":          "Settings",
		"err.invalid":             "Invalid value",
		"auth.required.password":  "Enter the password",
		"settings.lang":           "Interface language",
		"settings.theme":          "Theme",
		"settings.auto":           "Follow the browser or system",
		"settings.about":          "About you",
		"settings.about.help":     "Up to 300 characters. Everyone sees it on your public profile.",
		"settings.save":           "Save",
		"settings.busy":           "Saving…",
		"settings.saved":          "Saved.",
		"settings.password":       "Change password",
		"password.title":          "Change password",
		"password.current":        "Current password",
		"password.new":            "New password",
		"password.submit":         "Change password",
		"password.busy":           "Changing…",
		"password.back":           "Back to settings",
		"password.forced":         "An administrator gave you a temporary password. Choose your own to continue.",
		"password.changed":        "Password changed. You were signed out on other devices.",
		"password.conflict":       "The password was changed somewhere else. Try again.",
		"nav.settings":            "Settings",
		"nav.login":               "Sign in",
		"forgot.title":            "Password recovery",
		"forgot.text":             "We do not store email, so we cannot send a link. Write to the platform administrator: they will give you a temporary password that you must change after signing in.",
		"nav.logout":              "Sign out",
		"nav.account":             "My account",
		"auth.handle":             "Login",
		"auth.handle.help":        "3–32 characters: Latin letters, digits, _ . -  Everyone sees your login, and you cannot change it yourself.",
		"auth.password":           "Password",
		"auth.password.help":      "At least 8 characters.",
		"auth.remember":           "Remember me",
		"auth.password2":          "Password again",
		"auth.code":               "Group code",
		"auth.code.help":          "Your teacher gives it to you.",
		"err.code.wrong":          "This group code does not match",
		"err.password.mismatch":   "The passwords differ",
		"password.new2":           "New password again",
		"register.closed":         "Sign-up is closed: your teacher makes the account.",
		"auth.remember.help":      "For students only: authors and administrators sign in again after closing the browser.",
		"auth.required":           "Enter a login and a password",
		"err.handle.invalid":      "Login: 3–32 characters — Latin letters, digits, _ . -",
		"err.handle.taken":        "This login is not available, choose another",
		"err.password.short":      "At least 8 characters",
		"err.password.long":       "No more than 128 characters",
		"err.password.chars":      "The password has characters that are not allowed",
		"err.password.same":       "The password must differ from the login",
		"register.title":          "Sign up",
		"register.lead":           "Just a login and a password. We do not ask for email.",
		"register.submit":         "Create account",
		"register.busy":           "Creating…",
		"register.have":           "Already have an account?",
		"login.title":             "Sign in",
		"login.lead":              "After signing in you return to where you came from.",
		"login.submit":            "Sign in",
		"login.busy":              "Checking…",
		"login.wrong":             "Wrong login or password.",
		"login.expired":           "Your session has ended. Sign in again.",
		"login.forgot":            "Forgot your password?",
		"login.create":            "Create an account",
		"banner.limit":            "Too many attempts. Try again in %d s.",
		"banner.busy":             "The server is busy. Try again in a few seconds.",
		"me.title":                "My account",
		"role.student":            "student",
		"role.author":             "author",
		"role.admin":              "administrator",
		"error.forbidden.title":   "No access",
		"error.forbidden.text":    "This page needs another role.",
		"error.unavailable.title": "Temporarily unavailable",
		"error.unavailable.text":  "Signing in could not be checked. Try again in a minute.",
		"error.mustchange.title":  "A new password is required",
		"error.mustchange.text":   "An administrator gave you a temporary password. Choose your own to use the site.",
	},
}

// withNext adds the page to return to after signing in.
func withNext(path, next string) string {
	if next == "" {
		return path
	}
	return path + "?next=" + url.QueryEscape(next)
}

// onAuthPage tells whether the address is the sign-in or the sign-up page.
func onAuthPage(path string) bool {
	return strings.HasPrefix(path, "/login") || strings.HasPrefix(path, "/register")
}

func noticeRole(kind string) string {
	if kind == "ok" {
		return "status"
	}
	return "alert"
}

func noticeMark(kind string) string {
	switch kind {
	case "ok":
		return "✓"
	case "err":
		return "✕"
	}
	return "!"
}

// onPage tells whether the address is the page or below it.
func onPage(path, page string) bool {
	return path == page || strings.HasPrefix(path, page+"/") || strings.HasPrefix(path, page+"?")
}
