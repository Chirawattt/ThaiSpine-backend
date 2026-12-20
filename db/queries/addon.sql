-- name: ListAddons :many
SELECT id, name, active FROM addons WHERE store_id = @store_id ORDER BY id;

-- name: CreateAddon :one
INSERT INTO addons (store_id, name, active, created_by, updated_by) VALUES (@store_id, @name, @active, @actor, @actor) RETURNING id;

-- name: UpdateAddon :execrows
UPDATE addons SET name = @name, active = @active, updated_at = now(), updated_by = @actor WHERE id = @id AND store_id = @store_id;

-- name: DeleteAddon :execrows
DELETE FROM addons WHERE id = @id AND store_id = @store_id;

-- name: ListAddonOptions :many
SELECT id, addon_id, name, price, commission FROM addon_options WHERE store_id = @store_id ORDER BY addon_id, sort;

-- name: CreateAddonOption :one
INSERT INTO addon_options (store_id, addon_id, name, price, commission, sort)
VALUES (@store_id, @addon_id, @name, @price, @commission, @sort) RETURNING id;

-- name: UpdateAddonOption :execrows
UPDATE addon_options SET name = @name, price = @price, commission = @commission, sort = @sort
WHERE id = @id AND addon_id = @addon_id AND store_id = @store_id;

-- name: DeleteOtherAddonOptions :exec
DELETE FROM addon_options WHERE addon_id = @addon_id AND store_id = @store_id AND NOT (id = ANY(@keep::bigint[]));

-- name: ListAddonGroups :many
SELECT addon_id, group_id FROM addon_groups WHERE store_id = @store_id ORDER BY addon_id, group_id;

-- name: DeleteAddonGroups :exec
DELETE FROM addon_groups WHERE addon_id = @addon_id AND store_id = @store_id;

-- name: AddAddonGroup :exec
INSERT INTO addon_groups (store_id, addon_id, group_id) VALUES (@store_id, @addon_id, @group_id) ON CONFLICT DO NOTHING;
