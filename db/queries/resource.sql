-- name: ListFloors :many
SELECT id, name, active FROM floors WHERE store_id = @store_id ORDER BY id;

-- name: CreateFloor :one
INSERT INTO floors (store_id, name, active, created_by, updated_by) VALUES (@store_id, @name, @active, @actor, @actor) RETURNING id;

-- name: UpdateFloor :execrows
UPDATE floors SET name = @name, active = @active, updated_at = now(), updated_by = @actor WHERE id = @id AND store_id = @store_id;

-- name: DeleteFloor :execrows
DELETE FROM floors WHERE id = @id AND store_id = @store_id;

-- name: ListRooms :many
SELECT id, floor_id, name, code, color, private, active FROM rooms WHERE store_id = @store_id ORDER BY id;

-- name: CreateRoom :one
INSERT INTO rooms (store_id, floor_id, name, code, color, private, active, created_by, updated_by)
VALUES (@store_id, @floor_id, @name, @code, @color, @private, @active, @actor, @actor) RETURNING id;

-- name: UpdateRoom :execrows
UPDATE rooms SET floor_id = @floor_id, name = @name, code = @code, color = @color, private = @private, active = @active,
  updated_at = now(), updated_by = @actor
WHERE id = @id AND store_id = @store_id;

-- name: DeleteRoom :execrows
DELETE FROM rooms WHERE id = @id AND store_id = @store_id;

-- name: ListBeds :many
SELECT id, room_id, name, code, kind, active FROM beds WHERE store_id = @store_id ORDER BY id;

-- name: CreateBed :one
INSERT INTO beds (store_id, room_id, name, code, kind, active, created_by, updated_by)
VALUES (@store_id, @room_id, @name, @code, @kind, @active, @actor, @actor) RETURNING id;

-- name: UpdateBed :execrows
UPDATE beds SET room_id = @room_id, name = @name, code = @code, kind = @kind, active = @active, updated_at = now(), updated_by = @actor
WHERE id = @id AND store_id = @store_id;

-- name: DeleteBed :execrows
DELETE FROM beds WHERE id = @id AND store_id = @store_id;
