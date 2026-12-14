# BlackTrail

Учебная CTF-платформа на двух языках: статья, задание, флаг, следующий шаг.

- [Спецификация](docs/spec.md)
- [Схема базы данных](docs/schema.md)
- [Дизайн и кликабельный прототип](design/README.md)

Сейчас готов каркас: главная страница на двух языках, миграции и развёртывание. Регистрации и заданий
пока нет.

## Запуск

Нужен только Docker. Один раз создайте `.env` с паролями базы. PowerShell:

```powershell
function New-Secret {
    $bytes = New-Object byte[] 24
    [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
    -join ($bytes | ForEach-Object { $_.ToString('x2') })
}
"BLACKTRAIL_DB_OWNER_PASSWORD=$(New-Secret)", "BLACKTRAIL_DB_APP_PASSWORD=$(New-Secret)" |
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
sh test/schema/run.sh      # правила схемы на временном PostgreSQL
```

Тест миграций с настоящей базой запускается, если задана `BLACKTRAIL_TEST_DATABASE_URL`
(пустая база, суперпользователь). В CI это делается всегда.

## Устройство

| Папка | Что внутри |
|---|---|
| `cmd/blacktrail` | команды `serve`, `migrate`, `healthcheck` |
| `internal/config` | настройки из переменных `BLACKTRAIL_` |
| `internal/database` | миграции и права роли приложения |
| `internal/web` | маршруты, заголовки, шаблоны, статика |
| `migrations` | SQL в формате `goose` |
| `test` | проверки схемы и правил развёртывания |

Каждый маршрут перечислен в `internal/web/server.go` вместе с тем, кому он доступен; тест не даёт
добавить маршрут мимо списка.
