-- name: GetLoginUser :one
SELECT id, store_id, password_hash, coalesce(password_locked_until > now(), false)::bool AS locked
FROM users
WHERE active AND (lower(user_id) = lower(@identifier::text) OR lower(email) = lower(@identifier::text) OR phone = @phone::text)
LIMIT 1
FOR UPDATE;

-- name: FailPassword :exec
UPDATE users SET
  password_failed = CASE WHEN password_failed + 1 >= 5 THEN 0 ELSE password_failed + 1 END,
  password_locked_until = CASE WHEN password_failed + 1 >= 5 THEN now() + interval '5 minutes' ELSE password_locked_until END
WHERE id = @id;

-- name: ClearPasswordFails :exec
UPDATE users SET password_failed = 0, password_locked_until = NULL WHERE id = @id;

-- name: GetPINUser :one
SELECT id, pin_hash, coalesce(pin_locked_until > now(), false)::bool AS locked
FROM users
WHERE store_id = @store_id AND active AND lower(user_id) = lower(@login::text)
FOR UPDATE;

-- name: FailPIN :exec
UPDATE users SET
  pin_failed = CASE WHEN pin_failed + 1 >= 5 THEN 0 ELSE pin_failed + 1 END,
  pin_locked_until = CASE WHEN pin_failed + 1 >= 5 THEN now() + interval '5 minutes' ELSE pin_locked_until END
WHERE id = @id;

-- name: ClearPINFails :exec
UPDATE users SET pin_failed = 0, pin_locked_until = NULL WHERE id = @id;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, remember, expires_at)
VALUES (@token_hash, @user_id, @remember, now() + sqlc.arg(ttl_seconds)::int * interval '1 second');

-- name: SwitchSession :one
INSERT INTO sessions (token_hash, user_id, remember, expires_at)
SELECT @token_hash, @user_id, s.remember, s.expires_at FROM sessions s WHERE s.token_hash = @old_hash
RETURNING remember, extract(epoch FROM expires_at - now())::int AS ttl_seconds;

-- name: GetSession :one
SELECT u.id, u.store_id, u.role
FROM sessions s JOIN users u ON u.id = s.user_id
WHERE s.token_hash = @token_hash AND s.expires_at > now() AND u.active;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = @token_hash;

-- name: DeleteUserSessions :exec
DELETE FROM sessions WHERE user_id = @user_id AND token_hash <> @keep_hash;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at < now();

-- name: ListUsers :many
SELECT id, user_id, first_name, last_name, email, phone, role, active, photo
FROM users WHERE store_id = @store_id ORDER BY id;

-- name: GetUser :one
SELECT id, user_id, first_name, last_name, email, phone, role, active, photo
FROM users WHERE id = @id AND store_id = @store_id;

-- name: FindUserByLogin :one
SELECT id, store_id FROM users WHERE lower(user_id) = lower(@login::text);

-- name: CreateUser :one
INSERT INTO users (store_id, user_id, first_name, last_name, email, phone, role, active, photo, password_hash, pin_hash, created_by, updated_by)
VALUES (@store_id, @user_id, @first_name, @last_name, @email, @phone, @role, @active, @photo, @password_hash, @pin_hash, @actor, @actor)
RETURNING id;

-- name: UpdateUser :execrows
UPDATE users SET user_id = @user_id, first_name = @first_name, last_name = @last_name, email = @email, phone = @phone,
  role = @role, active = @active, photo = @photo, updated_at = now(), updated_by = @actor
WHERE id = @id AND store_id = @store_id;

-- name: DeleteUser :execrows
DELETE FROM users WHERE id = @id AND store_id = @store_id;

-- name: SetPassword :execrows
UPDATE users SET password_hash = @password_hash, password_failed = 0, password_locked_until = NULL, updated_at = now(), updated_by = @actor
WHERE id = @id AND store_id = @store_id;

-- name: SetPIN :execrows
UPDATE users SET pin_hash = @pin_hash, pin_failed = 0, pin_locked_until = NULL, updated_at = now(), updated_by = @actor
WHERE id = @id AND store_id = @store_id;

-- name: LockOwners :many
SELECT id FROM users WHERE store_id = @store_id AND role = 'owner' AND active ORDER BY id FOR UPDATE;

-- name: CountOwners :one
SELECT count(*) FROM users WHERE store_id = @store_id AND role = 'owner' AND active;

-- name: InsertAudit :exec
INSERT INTO audit_log (store_id, entity, entity_id, action, actor_user_id, diff)
VALUES (@store_id, @entity, @entity_id, @action, @actor_user_id, @diff);
