-- name: ListServiceGroups :many
SELECT id, name, active FROM service_groups WHERE store_id = @store_id ORDER BY sort, id;

-- name: CreateServiceGroup :one
INSERT INTO service_groups (store_id, name, active, sort, created_by, updated_by)
VALUES (@store_id, @name, @active, (SELECT coalesce(max(g.sort), 0) + 1 FROM service_groups g WHERE g.store_id = @store_id), @actor, @actor)
RETURNING id;

-- name: UpdateServiceGroup :execrows
UPDATE service_groups SET name = @name, active = @active, updated_at = now(), updated_by = @actor WHERE id = @id AND store_id = @store_id;

-- name: SortServiceGroup :exec
UPDATE service_groups SET sort = @sort WHERE id = @id AND store_id = @store_id;

-- name: DeleteServiceGroup :execrows
DELETE FROM service_groups WHERE id = @id AND store_id = @store_id;

-- name: ListServices :many
SELECT id, group_id, name, short, name_en, bed_kinds, active FROM services WHERE store_id = @store_id ORDER BY sort, id;

-- name: CreateService :one
INSERT INTO services (store_id, group_id, name, short, name_en, bed_kinds, active, sort, created_by, updated_by)
VALUES (@store_id, @group_id, @name, @short, @name_en, @bed_kinds, @active, (SELECT coalesce(max(s.sort), 0) + 1 FROM services s WHERE s.store_id = @store_id), @actor, @actor)
RETURNING id;

-- name: UpdateService :execrows
UPDATE services SET group_id = @group_id, name = @name, short = @short, name_en = @name_en, bed_kinds = @bed_kinds,
  active = @active, updated_at = now(), updated_by = @actor
WHERE id = @id AND store_id = @store_id;

-- name: SortService :exec
UPDATE services SET sort = @sort WHERE id = @id AND store_id = @store_id;

-- name: DeleteService :execrows
DELETE FROM services WHERE id = @id AND store_id = @store_id;

-- name: ListVariants :many
SELECT service_id, duration_min, price, cost, commission FROM service_variants
WHERE store_id = @store_id ORDER BY service_id, duration_min;

-- name: UpsertVariant :exec
INSERT INTO service_variants (store_id, service_id, duration_min, price, cost, commission)
VALUES (@store_id, @service_id, @duration_min, @price, @cost, @commission)
ON CONFLICT (service_id, duration_min) DO UPDATE SET price = excluded.price, cost = excluded.cost, commission = excluded.commission;

-- name: DeleteOtherVariants :exec
DELETE FROM service_variants WHERE service_id = @service_id AND store_id = @store_id AND NOT (duration_min = ANY(@durations::int[]));
