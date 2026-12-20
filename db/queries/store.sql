-- name: CreateStore :one
INSERT INTO stores (code, name, settings, receipt) VALUES (@code, @name, @settings, @receipt) RETURNING id;

-- name: FirstStore :one
SELECT id FROM stores ORDER BY id LIMIT 1;

-- name: GetStoreInfo :one
SELECT code, name, branch, email, phone, facebook, line_id, address FROM stores WHERE id = @id;

-- name: UpdateStoreInfo :exec
UPDATE stores SET name = @name, branch = @branch, email = @email, phone = @phone, facebook = @facebook,
  line_id = @line_id, address = @address, updated_at = now()
WHERE id = @id;

-- name: ListStoreHours :many
SELECT is_open, from_min, to_min FROM store_hours WHERE store_id = @store_id ORDER BY weekday;

-- name: UpsertStoreHour :exec
INSERT INTO store_hours (store_id, weekday, is_open, from_min, to_min)
VALUES (@store_id, @weekday, @is_open, @from_min, @to_min)
ON CONFLICT (store_id, weekday) DO UPDATE SET is_open = excluded.is_open, from_min = excluded.from_min, to_min = excluded.to_min;

-- name: GetSettings :one
SELECT settings FROM stores WHERE id = @id;

-- name: SetSettings :exec
UPDATE stores SET settings = @settings, updated_at = now() WHERE id = @id;

-- name: GetReceipt :one
SELECT receipt FROM stores WHERE id = @id;

-- name: SetReceipt :exec
UPDATE stores SET receipt = @receipt, updated_at = now() WHERE id = @id;

-- name: ListChannels :many
SELECT id, name, kind, active, commission, pay_day FROM channels WHERE store_id = @store_id ORDER BY id;

-- name: GetChannelKind :one
SELECT kind FROM channels WHERE id = @id AND store_id = @store_id;

-- name: CreateChannel :one
INSERT INTO channels (store_id, name, kind, active, commission, pay_day, created_by, updated_by)
VALUES (@store_id, @name, @kind, @active, @commission, @pay_day, @actor, @actor) RETURNING id;

-- name: UpdateChannel :execrows
UPDATE channels SET name = @name, active = @active, commission = @commission, pay_day = @pay_day, updated_at = now(), updated_by = @actor
WHERE id = @id AND store_id = @store_id;

-- name: DeleteChannel :execrows
DELETE FROM channels WHERE id = @id AND store_id = @store_id;

-- name: ListPayChannels :many
SELECT id, method, name, active, logo, bank, account_name, account_no, prompt_pay
FROM pay_channels WHERE store_id = @store_id ORDER BY id;

-- name: GetPayChannelMethod :one
SELECT method FROM pay_channels WHERE id = @id AND store_id = @store_id;

-- name: CreatePayChannel :one
INSERT INTO pay_channels (store_id, method, name, active, logo, bank, account_name, account_no, prompt_pay, created_by, updated_by)
VALUES (@store_id, @method, @name, @active, @logo, @bank, @account_name, @account_no, @prompt_pay, @actor, @actor) RETURNING id;

-- name: UpdatePayChannel :execrows
UPDATE pay_channels SET name = @name, active = @active, logo = @logo, bank = @bank, account_name = @account_name,
  account_no = @account_no, prompt_pay = @prompt_pay, updated_at = now(), updated_by = @actor
WHERE id = @id AND store_id = @store_id;

-- name: DeletePayChannel :execrows
DELETE FROM pay_channels WHERE id = @id AND store_id = @store_id;
