-- Points, the leaderboard and public profiles. Points are always the sum of the solves:
-- there is no separate counter that could drift. Only active students are ranked; the order is
-- points, then who reached them first, then the id, so it is the same on every page.

-- name: Leaderboard :many
SELECT u.id, u.handle, SUM(s.points)::int AS points, count(*)::int AS solves,
       MAX(s.solved_at)::timestamptz AS last_at
FROM users u
JOIN solves s ON s.user_id = u.id
WHERE u.role = 'student' AND u.active
GROUP BY u.id
ORDER BY points DESC, last_at ASC, u.id ASC
LIMIT @max_rows;

-- name: UserTotals :one
SELECT COALESCE(SUM(points), 0)::int AS points, count(*)::int AS solves
FROM solves WHERE user_id = @user_id;

-- name: UserRank :one
-- No row when the person is not ranked: not an active student, or nothing solved yet.
WITH board AS (
    SELECT u.id,
           row_number() OVER (ORDER BY SUM(s.points) DESC, MAX(s.solved_at) ASC, u.id ASC) AS place
    FROM users u
    JOIN solves s ON s.user_id = u.id
    WHERE u.role = 'student' AND u.active
    GROUP BY u.id
)
SELECT place::int AS rank FROM board WHERE id = @user_id;

-- name: ProfileByHandle :one
-- A blocked account has no public profile, and neither has staff: the board is the
-- students', and a page that exists only for them would name the staff.
SELECT id, handle, about, created_at FROM users
WHERE lower(handle) = lower(@handle) AND active AND role = 'student';

-- name: PublicProfileByID :one
SELECT id, handle, about, created_at FROM users WHERE id = @id AND active;

-- name: RecentSolves :many
-- The latest tasks the person has answered in, only those that are published now: a profile
-- must not name a draft or an unpublished task.
SELECT t.slug, t.title_en, t.title_uk, tp.track,
       SUM(sv.points)::int AS points, MAX(sv.solved_at)::timestamptz AS solved_at
FROM solves sv
JOIN questions q ON q.id = sv.question_id
JOIN tasks t ON t.id = q.task_id
JOIN topics tp ON tp.id = t.topic_id
WHERE sv.user_id = @user_id AND t.status = 'published' AND tp.status = 'published'
GROUP BY t.id, tp.id
ORDER BY MAX(sv.solved_at) DESC, t.id DESC
LIMIT @max_rows;
