package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/AllForOne7/BlackTrail/internal/learn"
)

// DemoAnswers are the answers of the demo tasks. They are public on purpose:
// the demo exists to try the platform, and its tasks are not for a real course.
var DemoAnswers = map[string]string{"dir": "/old-shop/", "flag": "BT{demo}", "dir2": "/files/"}

type demoQuestion struct {
	key, promptUK, promptEN string
	points                  int
	format                  string
}

type demoTask struct {
	slug             string
	position         int
	difficulty       int
	titleUK, titleEN string
	bodyUK, bodyEN   string
	connection       string
	questions        []demoQuestion
	hintsUK, hintsEN []string
	stepsUK, stepsEN string
}

var demoTasks = []demoTask{
	{
		slug: "demo-forgotten-backup", position: 1, difficulty: 2,
		titleUK: "Забута резервна копія", titleEN: "The forgotten backup",
		bodyUK:     "Невелика крамниця переїхала на новий рушій. Старий сайт прибрали, але адміністратор поспішав. Знайдіть, що він залишив на сервері, і заберіть прапор.\n\n## Умови\n\n- Атакуйте тільки адресу із завдання.\n- Перебір паролів не потрібен.",
		bodyEN:     "A small shop moved to a new engine. The old site was taken down, but the administrator was in a hurry. Find what was left on the server and take the flag.\n\n## Rules\n\n- Attack only the address given in the task.\n- Guessing passwords is not needed.",
		stepsUK:    "1. Подивіться, які файли сайт показує пошуковим роботам.\n2. Перевірте, чи доступні каталоги, які там заборонено індексувати.\n3. Пошукайте поруч копії з розширеннями на кшталт `.bak` або `.zip`.",
		stepsEN:    "1. See which files the site shows to search robots.\n2. Check whether the directories it forbids to index are reachable.\n3. Look next to them for copies with extensions like `.bak` or `.zip`.",
		connection: "http://lab.example.test:8080",
		questions: []demoQuestion{
			{"dir", "Як називається каталог, заборонений для роботів?", "What is the directory that is forbidden to robots called?", 40, "/name/"},
			{"flag", "Який прапор лежить у резервній копії?", "Which flag is in the backup copy?", 60, "BT{...}"},
		},
		hintsUK: []string{"Почніть з файлу, який читають пошукові роботи.", "Заборонений у ньому каталог нікуди не зник.", "Шукайте архів з тією самою назвою, що й каталог."},
		hintsEN: []string{"Start with the file that search robots read.", "The directory it forbids has not gone anywhere.", "Look for an archive with the same name as the directory."},
	},
	{
		slug: "demo-open-directory", position: 2, difficulty: 1,
		titleUK: "Відкритий каталог", titleEN: "The open directory",
		bodyUK: "Сервер показує список файлів замість сторінки. Знайдіть каталог, у якому лежать завантаження.",
		bodyEN: "The server shows a list of files instead of a page. Find the directory that holds the uploads.",
		questions: []demoQuestion{
			{"dir2", "Який каталог містить завантаження?", "Which directory holds the uploads?", 30, "/name/"},
		},
	},
}

// SeedDemo adds a demo topic with two tasks, for trying the platform. It does
// nothing when they exist. The answers are stored as HMAC under key, like any
// other answer. The action is written to the audit log.
func (s *Store) SeedDemo(ctx context.Context, key []byte, actor string) (created bool, err error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var topicID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO topics (track, slug, position, status, title_uk, title_en, description_uk, description_en)
		VALUES ('attack', 'demo-hidden-paths', 1, 'published', 'Приховані шляхи (демо)', 'Hidden paths (demo)',
		        'Демонстраційна тема для перевірки платформи.', 'A demo topic for trying the platform.')
		ON CONFLICT (slug) DO NOTHING RETURNING id`).Scan(&topicID)
	if err == pgx.ErrNoRows {
		return false, nil // already there
	}
	if err != nil {
		return false, fmt.Errorf("creating the demo topic: %w", err)
	}
	for _, t := range demoTasks {
		var taskID int64
		err = tx.QueryRow(ctx, `
			INSERT INTO tasks (topic_id, slug, position, difficulty, status, title_uk, title_en, body_uk, body_en, steps_uk, steps_en, connection)
			VALUES ($1, $2, $3, $4, 'published', $5, $6, $7, $8, $9, $10, $11) RETURNING id`,
			topicID, t.slug, t.position, t.difficulty, t.titleUK, t.titleEN, t.bodyUK, t.bodyEN, t.stepsUK, t.stepsEN, t.connection).Scan(&taskID)
		if err != nil {
			return false, fmt.Errorf("creating a demo task: %w", err)
		}
		for i, q := range t.questions {
			var qid int64
			err = tx.QueryRow(ctx, `
				INSERT INTO questions (task_id, position, prompt_uk, prompt_en, points, format_hint)
				VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, taskID, i+1, q.promptUK, q.promptEN, q.points, q.format).Scan(&qid)
			if err != nil {
				return false, fmt.Errorf("creating a demo question: %w", err)
			}
			if _, err = tx.Exec(ctx, `UPDATE questions SET answer_mac = $2 WHERE id = $1`,
				qid, learn.AnswerMAC(key, qid, DemoAnswers[q.key])); err != nil {
				return false, fmt.Errorf("storing a demo answer: %w", err)
			}
		}
		for i := range t.hintsUK {
			if _, err = tx.Exec(ctx, `INSERT INTO hints (task_id, position, text_uk, text_en) VALUES ($1, $2, $3, $4)`,
				taskID, i+1, t.hintsUK[i], t.hintsEN[i]); err != nil {
				return false, fmt.Errorf("creating a demo hint: %w", err)
			}
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_log (actor_handle, action, target_type, target_id) VALUES ($1, 'demo.seed', 'topic', $2)`, actor, topicID); err != nil {
		return false, fmt.Errorf("writing the audit log: %w", err)
	}
	return true, tx.Commit(ctx)
}
