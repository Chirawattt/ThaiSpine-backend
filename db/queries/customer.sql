-- name: ListCustomerOptions :many
SELECT id, name, active FROM customer_options WHERE store_id = @store_id AND kind = @kind ORDER BY id;

-- name: GetCustomerOptionID :one
SELECT id FROM customer_options WHERE store_id = @store_id AND kind = @kind AND name = @name;

-- name: CreateCustomerOption :one
INSERT INTO customer_options (store_id, kind, name, active, created_by, updated_by)
VALUES (@store_id, @kind, @name, @active, @actor, @actor) RETURNING id;

-- name: UpdateCustomerOption :execrows
UPDATE customer_options SET name = @name, active = @active, updated_at = now(), updated_by = @actor
WHERE id = @id AND store_id = @store_id AND kind = @kind;

-- name: DeleteCustomerOption :execrows
DELETE FROM customer_options WHERE id = @id AND store_id = @store_id AND kind = @kind;

-- name: ListCustomers :many
SELECT c.id, c.member_code, c.nickname, c.phone, c.first_name, c.last_name, c.gender, c.age_range,
  coalesce(n.name, '')::text AS nationality,
  coalesce(to_char(c.birthday, 'YYYY-MM-DD'), '')::text AS birthday,
  coalesce(o.name, '')::text AS occupation,
  c.email, c.tax_id, c.address, c.line_id,
  to_char(c.created_at AT TIME ZONE 'Asia/Bangkok', 'YYYY-MM-DD')::text AS created_on
FROM customers c
LEFT JOIN customer_options n ON n.id = c.nationality_id
LEFT JOIN customer_options o ON o.id = c.occupation_id
WHERE c.store_id = @store_id AND (@only_id::bigint = 0 OR c.id = @only_id::bigint)
ORDER BY c.id;

-- name: CreateCustomer :one
INSERT INTO customers (store_id, member_code, nickname, phone, first_name, last_name, gender, age_range,
  nationality_id, occupation_id, birthday, email, tax_id, address, line_id, created_by, updated_by)
VALUES (@store_id, @member_code, @nickname, @phone, @first_name, @last_name, @gender, @age_range,
  sqlc.narg(nationality_id), sqlc.narg(occupation_id), nullif(@birthday::text, '')::date, @email, @tax_id, @address, @line_id, @actor, @actor)
RETURNING id;

-- name: UpdateCustomer :execrows
UPDATE customers SET nickname = @nickname, phone = @phone, first_name = @first_name, last_name = @last_name,
  gender = @gender, age_range = @age_range, nationality_id = sqlc.narg(nationality_id), occupation_id = sqlc.narg(occupation_id),
  birthday = nullif(@birthday::text, '')::date, email = @email, tax_id = @tax_id, address = @address, line_id = @line_id,
  updated_at = now(), updated_by = @actor
WHERE id = @id AND store_id = @store_id;

-- name: ListCustomerNotes :many
SELECT customer_id, text, to_char(created_at AT TIME ZONE 'Asia/Bangkok', 'YYYY-MM-DD')::text AS noted_on
FROM customer_notes
WHERE store_id = @store_id AND (@only_id::bigint = 0 OR customer_id = @only_id::bigint)
ORDER BY id;

-- name: AddCustomerNote :execrows
INSERT INTO customer_notes (store_id, customer_id, text, created_by)
SELECT c.store_id, c.id, @text, @actor FROM customers c WHERE c.id = @customer_id AND c.store_id = @store_id;

-- name: NextCounter :one
INSERT INTO counters (store_id, key, value) VALUES (@store_id, @key, 1)
ON CONFLICT (store_id, key) DO UPDATE SET value = counters.value + 1
RETURNING value;

-- name: HasMasterData :one
SELECT (EXISTS (SELECT 1 FROM rooms r WHERE r.store_id = @store_id) OR EXISTS (SELECT 1 FROM services s WHERE s.store_id = @store_id))::bool;
