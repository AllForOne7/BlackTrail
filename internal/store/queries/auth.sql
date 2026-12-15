-- Queries of accounts and sessions. Time always comes from the application, so
-- that tests with a fake clock and the database agree.

-- name: InsertUser :one
-- The role is never set by the caller: it comes from the column default.
INSERT INTO users (handle, password_hash)
VALUES (@handle, @password_hash)
RETURNING id, handle, role, active, must_change_password, created_at;

-- name: AccountByHandle :one
SELECT id, handle, password_hash, role, active, must_change_password, created_at
FROM users
WHERE lower(handle) = lower(@handle);

-- name: AccountByID :one
SELECT id, handle, password_hash, role, active, must_change_password, created_at
FROM users
WHERE id = @id;

-- name: InsertSession :exec
INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, expires_at)
VALUES (@token_hash, @user_id, @now, @now, @expires_at);

-- name: InsertSessionIfCurrent :execrows
-- Adds a session only while the account still has this password hash and is
-- active. FOR SHARE makes a concurrent password change or switch-off wait for
-- this statement, or this statement wait for it and then see the new state.
INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, expires_at)
SELECT @token_hash, u.id, @now, @now, @expires_at
FROM users u
WHERE u.id = @user_id AND u.password_hash = @password_hash AND u.active
FOR SHARE OF u;

-- name: TrimSessions :exec
-- Keeps the newest sessions of a user and removes the rest.
DELETE FROM sessions AS d
WHERE d.user_id = @user_id
  AND d.token_hash IN (
      SELECT s.token_hash FROM sessions s
      WHERE s.user_id = @user_id
      ORDER BY s.created_at DESC, s.token_hash
      OFFSET @keep::int);

-- name: SessionByHash :one
SELECT u.id, u.handle, u.role, u.active, u.must_change_password, u.created_at,
       coalesce(u.lang, '')::text AS lang, coalesce(u.theme, '')::text AS theme,
       s.last_seen_at, s.expires_at
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = @token_hash AND s.expires_at > @now AND u.active;

-- name: TouchSession :exec
UPDATE sessions SET last_seen_at = @now
WHERE token_hash = @token_hash AND last_seen_at < @older_than;

-- name: EndSession :exec
DELETE FROM sessions WHERE token_hash = @token_hash;

-- name: EndUserSessions :exec
DELETE FROM sessions WHERE user_id = @user_id;

-- name: EndOtherSessions :exec
DELETE FROM sessions WHERE user_id = @user_id AND token_hash <> @keep;

-- name: ReplacePasswordHash :execrows
-- Compare and swap: succeeds only if nobody changed the hash since it was read.
-- A new password also clears the demand to change it.
UPDATE users
SET password_hash = @new_hash, must_change_password = false, updated_at = @now
WHERE id = @id AND password_hash = @old_hash;

-- name: RotatePasswordHash :execrows
-- The same swap for a re-hash with new settings: the password stays the same.
UPDATE users
SET password_hash = @new_hash, updated_at = @now
WHERE id = @id AND password_hash = @old_hash;

-- name: DeleteStaleSessions :execrows
DELETE FROM sessions WHERE expires_at <= @now OR last_seen_at < @idle_before;

-- name: ProfileByID :one
SELECT coalesce(lang, '')::text AS lang, coalesce(theme, '')::text AS theme, about
FROM users
WHERE id = @id;

-- name: UpdateProfile :execrows
-- An empty language or theme means "no choice": NULL, so the cookie or the system decides.
UPDATE users
SET lang = nullif(@lang::text, ''), theme = nullif(@theme::text, ''), about = @about, updated_at = @now
WHERE id = @id;

-- name: InsertStaff :one
-- Made from the command line only. The first password must be changed at once.
INSERT INTO users (handle, password_hash, role, must_change_password)
VALUES (@handle, @password_hash, @role, true)
RETURNING id, handle, role, active, must_change_password, created_at;

-- name: SetTemporaryPassword :execrows
UPDATE users
SET password_hash = @password_hash, must_change_password = true, updated_at = @now
WHERE id = @id;

-- name: InsertAudit :exec
INSERT INTO audit_log (actor_handle, action, target_type, target_id, details)
VALUES (@actor_handle, @action, @target_type, @target_id::bigint, @details::jsonb);
