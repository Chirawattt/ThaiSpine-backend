-- name: ListWageItems :many
-- jobs up to today that are not cancelled; counts = started, finished or paid in full
SELECT i.id, o.order_no, to_char(i.business_date, 'YYYY-MM-DD')::text AS date, i.service_id, i.duration_min, i.start_min, i.is_request,
  coalesce(i.staff_id, 0)::bigint AS staff,
  (coalesce(i.commission, 0) + coalesce((SELECT sum(a.commission) FROM order_item_addons a WHERE a.item_id = i.id), 0))::bigint AS commission,
  coalesce(i.request_fee, 0)::bigint AS request_fee,
  coalesce((SELECT array_agg(a.name ORDER BY a.id) FROM order_item_addons a WHERE a.item_id = i.id), '{}')::text[] AS addons,
  (o.status IN ('in_service', 'completed') OR o.receipt_no IS NOT NULL)::bool AS counts
FROM order_items i JOIN orders o ON o.id = i.order_id
WHERE i.store_id = @store_id AND i.live AND i.business_date <= (@today::text)::date
ORDER BY i.business_date, i.start_min, i.id;

-- name: ListWageAttendance :many
SELECT staff_id, to_char(work_date, 'YYYY-MM-DD')::text AS date, max(guarantee)::bigint AS guarantee
FROM attendance WHERE store_id = @store_id
GROUP BY staff_id, work_date;

-- name: ListWageClears :many
SELECT c.id, c.staff_id, to_char(c.until_date, 'YYYY-MM-DD')::text AS until, c.total,
  to_char(c.cleared_at AT TIME ZONE 'Asia/Bangkok', 'YYYY-MM-DD')::text AS date,
  (extract(hour FROM c.cleared_at AT TIME ZONE 'Asia/Bangkok') * 60 + extract(minute FROM c.cleared_at AT TIME ZONE 'Asia/Bangkok'))::int AS at,
  coalesce(u.first_name, '')::text AS cleared_by, (c.voided_at IS NOT NULL)::bool AS voided
FROM wage_clears c LEFT JOIN users u ON u.id = c.cleared_by
WHERE c.store_id = @store_id
ORDER BY c.id;

-- name: ListWageClearDays :many
SELECT d.clear_id, c.staff_id, to_char(d.work_date, 'YYYY-MM-DD')::text AS date, d.amount, (c.voided_at IS NOT NULL)::bool AS voided
FROM wage_clear_days d JOIN wage_clears c ON c.id = d.clear_id
WHERE c.store_id = @store_id
ORDER BY d.clear_id, d.work_date;

-- name: LockStaff :many
-- serializes clearing and cancelling per therapist
SELECT id FROM staff WHERE store_id = @store_id AND id = ANY(@staff_ids::bigint[]) ORDER BY id FOR NO KEY UPDATE;

-- name: AddWageClear :one
INSERT INTO wage_clears (store_id, staff_id, until_date, total, cleared_by)
VALUES (@store_id, @staff_id, (@until::text)::date, @total, @actor)
RETURNING id;

-- name: AddWageClearDay :exec
INSERT INTO wage_clear_days (clear_id, work_date, amount)
VALUES (@clear_id, (@date::text)::date, @amount);

-- name: VoidWageClear :execrows
UPDATE wage_clears SET voided_at = now(), voided_by = @actor::bigint
WHERE id = @id AND store_id = @store_id AND voided_at IS NULL;

-- name: WageClearExists :one
SELECT EXISTS (SELECT 1 FROM wage_clears WHERE id = @id AND store_id = @store_id)::bool;

-- name: DeleteAttendanceDay :execrows
DELETE FROM attendance WHERE store_id = @store_id AND staff_id = @staff_id AND work_date = (@date::text)::date;
