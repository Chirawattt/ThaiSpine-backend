-- name: ListStaffTypes :many
SELECT id, name, request_fee, guarantee FROM staff_types WHERE store_id = @store_id ORDER BY id;

-- name: CreateStaffType :one
INSERT INTO staff_types (store_id, name, request_fee, guarantee, created_by, updated_by)
VALUES (@store_id, @name, @request_fee, @guarantee, @actor, @actor) RETURNING id;

-- name: UpdateStaffType :execrows
UPDATE staff_types SET name = @name, request_fee = @request_fee, guarantee = @guarantee, updated_at = now(), updated_by = @actor
WHERE id = @id AND store_id = @store_id;

-- name: DeleteStaffType :execrows
DELETE FROM staff_types WHERE id = @id AND store_id = @store_id;

-- name: ListStaff :many
SELECT id, type_id, nickname, first_name, last_name, phone, email, gender, photo, work_days, all_services, active
FROM staff WHERE store_id = @store_id ORDER BY id;

-- name: CreateStaff :one
INSERT INTO staff (store_id, type_id, nickname, first_name, last_name, phone, email, gender, photo, work_days, all_services, active, created_by, updated_by)
VALUES (@store_id, @type_id, @nickname, @first_name, @last_name, @phone, @email, @gender, @photo, @work_days, @all_services, @active, @actor, @actor)
RETURNING id;

-- name: UpdateStaff :execrows
UPDATE staff SET type_id = @type_id, nickname = @nickname, first_name = @first_name, last_name = @last_name, phone = @phone,
  email = @email, gender = @gender, photo = @photo, work_days = @work_days, all_services = @all_services, active = @active,
  updated_at = now(), updated_by = @actor
WHERE id = @id AND store_id = @store_id;

-- name: DeleteStaff :execrows
DELETE FROM staff WHERE id = @id AND store_id = @store_id;

-- name: ListStaffSkills :many
SELECT staff_id, service_id FROM staff_skills WHERE store_id = @store_id ORDER BY staff_id, service_id;

-- name: DeleteStaffSkills :exec
DELETE FROM staff_skills WHERE staff_id = @staff_id AND store_id = @store_id;

-- name: AddStaffSkill :exec
INSERT INTO staff_skills (store_id, staff_id, service_id) VALUES (@store_id, @staff_id, @service_id) ON CONFLICT DO NOTHING;

-- name: GetCommissionMode :one
SELECT commission_mode FROM stores WHERE id = @id;

-- name: SetCommissionMode :exec
UPDATE stores SET commission_mode = @commission_mode, updated_at = now() WHERE id = @id;

-- name: ListCommissionRates :many
SELECT v.service_id, v.duration_min, coalesce(r.staff_type_id, r.staff_id)::bigint AS ref, r.amount
FROM commission_rates r JOIN service_variants v ON v.id = r.variant_id
WHERE r.store_id = @store_id;

-- name: DeleteCommissionRates :exec
DELETE FROM commission_rates WHERE store_id = @store_id;

-- name: AddCommissionRate :exec
INSERT INTO commission_rates (store_id, variant_id, staff_type_id, staff_id, amount)
SELECT v.store_id, v.id, t.id, s.id, @amount::bigint
FROM service_variants v
LEFT JOIN staff_types t ON t.id = @ref::bigint AND t.store_id = v.store_id
LEFT JOIN staff s ON s.id = @ref::bigint AND s.store_id = v.store_id
WHERE v.store_id = @store_id AND v.service_id = @service_id AND v.duration_min = @duration_min
  AND (t.id IS NOT NULL OR s.id IS NOT NULL);

-- name: SetBaseCommission :exec
UPDATE service_variants SET commission = @commission
WHERE store_id = @store_id AND service_id = @service_id AND duration_min = @duration_min;
