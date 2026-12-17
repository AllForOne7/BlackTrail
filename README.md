# BlackTrail

Учебная CTF-платформа на двух языках: статья, задание, флаг, следующий шаг.

- [Спецификация](docs/spec.md)
- [Схема базы данных](docs/schema.md)
- [Регистрация, вход и сессии](docs/auth.md)
- [Развёртывание за обратным прокси, обновление, диагностика](docs/deploy.md)
- [Резервные копии, восстановление, очистка файлов](docs/backup.md)
- [Дизайн и кликабельный прототип](design/README.md)

Сейчас готовы: главная страница на двух языках, две темы, миграции, развёртывание, регистрация (в том
числе по коду группы), вход («запомнить меня»), выход, аккаунт и настройки (в том числе удаление
аккаунта), каталог заданий, рейтинг, публичный профиль и личный кабинет, статьи с проверочным тестом в
конце, редактор для авторов и администраторов (предпросмотр Markdown и «как студент»), библиотека
файлов, статистика ошибок, отчёт «Навчання» (кто какие статьи открыл и как сдал тест; видит только
администратор), журнал действий, очистка файлов, резервные копии и восстановление. Даты на страницах
киевские, база и журналы сервера хранят UTC.

Первого администратора создаёт команда на сервере (пароль печатается один раз и меняется при первом входе):

```sh
docker compose run --rm api admin create <ник>
docker compose run --rm api admin reset <ник>   # забытый пароль
```

## Запуск

На Windows проще всего `Start.bat`: он создаёт `.env`, собирает образ, **перед миграциями сохраняет копию
базы** в `backups\pre-migrate-*.dump` (без копии обновление не продолжается), поднимает контейнеры и
открывает сайт. `Stop.bat` останавливает их, данные остаются; `Stop.bat purge` удаляет и данные, и
`.env` (с ключом ответов: сохраните его отдельно).

Вручную. Нужен только Docker. Один раз создайте `.env` с паролями базы. PowerShell:

```powershell
function New-Secret($length = 24) {
    $bytes = New-Object byte[] $length
    [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
    -join ($bytes | ForEach-Object { $_.ToString('x2') })
}
"BLACKTRAIL_DB_OWNER_PASSWORD=$(New-Secret)", "BLACKTRAIL_DB_APP_PASSWORD=$(New-Secret)", "BLACKTRAIL_ANSWER_KEY=$(New-Secret 32)" |
    Set-Content -Encoding ascii .env
```

Затем миграции и запуск:

```sh
docker compose -f compose.yml -f compose.migrate.yml run --build --rm api migrate
docker compose up -d
```

Сайт: <http://localhost:8000>. Миграции повторяют после каждого обновления кода, перед `up`.

Пароли задаются при первом создании тома базы. Если потерять `.env`, старый том с новыми паролями не
заработает.

## Разработка

Нужен Go 1.26.

```sh
go test ./...
go tool templ generate     # после правки *.templ; результат коммитится
go tool -modfile=tools/sqlc.mod sqlc generate   # после правки internal/store/queries/*.sql; результат коммитится
sh test/schema/run.sh      # правила схемы на временном PostgreSQL
```

Тест миграций с настоящей базой запускается, если задана `BLACKTRAIL_TEST_DATABASE_URL`
(подключение суперпользователя: тесты создают свои базы и роли и убирают их). В CI это делается всегда.

## Устройство

| Папка | Что внутри |
|---|---|
| `cmd/blacktrail` | команды `serve`, `migrate`, `healthcheck`, `admin` |
| `internal/config` | настройки из переменных `BLACKTRAIL_` |
| `internal/auth` | пароли (argon2id), сессии, лимиты входа; не знает про HTTP |
| `internal/ratelimit` | счётчики попыток в памяти |
| `internal/store` | SQL для аккаунтов и сессий (sqlc), транзакции |
| `internal/database` | миграции и права роли приложения (по таблицам и колонкам, `appGrants`) |
| `internal/learn` | каталог, задания, ответы, статьи, тесты после статей, рейтинг |
| `internal/study` | отчёт о чтении статей и тестах (только администратор) |
| `internal/editor`, `internal/library` | редактор контента, библиотека файлов |
| `internal/people`, `internal/audit`, `internal/attempts` | пользователи, журнал, статистика ошибок |
| `internal/files`, `internal/sweep`, `internal/upkeep` | файлы на диске, проверка хранилища, фоновая уборка |
| `internal/localtime` | зона `Europe/Kyiv`, вшита в программу |
| `internal/web` | маршруты, заголовки, шаблоны, статика |
| `migrations` | SQL в формате `goose` |
| `test` | проверки схемы и правил развёртывания |

Каждый маршрут перечислен в `internal/web/server.go` вместе с тем, кому он доступен; тест не даёт
добавить маршрут мимо списка.

## Настройки входа

Необязательные переменные в `.env` (значения по умолчанию подходят для одного сервера):
`BLACKTRAIL_COOKIE_SECURE` — `true`, когда сайт отдаётся по HTTPS через прокси (с `BLACKTRAIL_TLS`
включается сам); `BLACKTRAIL_TLS=selfsigned` и `BLACKTRAIL_TLS_HOSTS` — HTTPS без домена и прокси
(см. `docs/deploy.md`);
`BLACKTRAIL_TRUSTED_PROXIES` — сети обратных прокси, чтобы читать настоящий адрес из
`X-Forwarded-For`; `BLACKTRAIL_LOGIN_PER_MINUTE`, `BLACKTRAIL_LOGIN_ADDR_PER_MINUTE`,
`BLACKTRAIL_REGISTER_PER_HOUR` — лимиты; `BLACKTRAIL_REGISTRATION` (`open` или `closed`) и
`BLACKTRAIL_REGISTRATION_CODE` — кто может зарегистрироваться; `BLACKTRAIL_ORPHAN_CLEANUP` и
`BLACKTRAIL_ORPHAN_MIN_AGE_HOURS` — проверка файлового хранилища; `BLACKTRAIL_PORT` — порт для
`compose.port.yml`; `BLACKTRAIL_HASH_CONCURRENCY` — сколько паролей хешируется
одновременно. Подробности и обоснование чисел — в [docs/auth.md](docs/auth.md).
