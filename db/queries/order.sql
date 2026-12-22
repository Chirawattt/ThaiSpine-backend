-- name: ListQueue :many
SELECT staff_id FROM attendance
WHERE store_id = @store_id AND work_date = (@work_date::text)::date AND ended_at IS NULL
ORDER BY queue_pos, started_at, id;

-- name: StartWork :exec
INSERT INTO attendance (store_id, staff_id, work_date, queue_pos, started_by, guarantee)
VALUES (@store_id, @staff_id, (@work_date::text)::date,
  (SELECT coalesce(max(a.queue_pos), 0) + 1 FROM attendance a WHERE a.store_id = @store_id AND a.work_date = (@work_date::text)::date),
  @actor,
  -- the guarantee of a day is fixed by its first clock-in
  coalesce(
    (SELECT a.guarantee FROM attendance a WHERE a.store_id = @store_id AND a.staff_id = @staff_id AND a.work_date = (@work_date::text)::date ORDER BY a.id LIMIT 1),
    (SELECT t.guarantee FROM staff s JOIN staff_types t ON t.id = s.type_id WHERE s.id = @staff_id), 0))
ON CONFLICT (staff_id, work_date) WHERE ended_at IS NULL DO NOTHING;

-- name: EndWork :exec
UPDATE attendance SET ended_at = now(), ended_by = @actor::bigint
WHERE store_id = @store_id AND staff_id = @staff_id AND work_date = (@work_date::text)::date AND ended_at IS NULL;

-- name: SetQueuePos :exec
UPDATE attendance SET queue_pos = @queue_pos
WHERE store_id = @store_id AND staff_id = @staff_id AND work_date = (@work_date::text)::date AND ended_at IS NULL;

-- name: ListOrders :many
SELECT id, order_no, to_char(business_date, 'YYYY-MM-DD')::text AS date, channel_id, agency_ref, phone, note, status, cancel_reason,
  tip, pay_note, coalesce(receipt_no, '')::text AS receipt_no
FROM orders
WHERE store_id = @store_id AND business_date >= (@from_date::text)::date AND (@only_id::bigint = 0 OR id = @only_id::bigint)
ORDER BY business_date, id;

-- name: ListOrderGuests :many
SELECT g.id, g.order_id, coalesce(g.customer_id, 0)::bigint AS customer, g.name
FROM order_guests g JOIN orders o ON o.id = g.order_id
WHERE g.store_id = @store_id AND o.business_date >= (@from_date::text)::date AND (@only_id::bigint = 0 OR o.id = @only_id::bigint)
ORDER BY g.id;

-- name: ListOrderItems :many
SELECT i.id, i.guest_id, i.service_id, i.duration_min, i.price, i.start_min,
  coalesce(i.staff_id, 0)::bigint AS staff, coalesce(i.bed_id, 0)::bigint AS bed, i.is_request
FROM order_items i
WHERE i.store_id = @store_id AND i.business_date >= (@from_date::text)::date AND (@only_id::bigint = 0 OR i.order_id = @only_id::bigint)
ORDER BY i.id;

-- name: ListOrderAddons :many
SELECT a.id, a.item_id, a.addon_id, a.option_id, a.name, a.price, a.commission
FROM order_item_addons a JOIN order_items i ON i.id = a.item_id
WHERE a.store_id = @store_id AND i.business_date >= (@from_date::text)::date AND (@only_id::bigint = 0 OR i.order_id = @only_id::bigint)
ORDER BY a.id;

-- name: CreateOrder :one
INSERT INTO orders (store_id, order_no, business_date, channel_id, agency_ref, phone, note, created_by, updated_by)
VALUES (@store_id, @order_no, (@date::text)::date, @channel_id, @agency_ref, @phone, @note, @actor, @actor)
RETURNING id;

-- name: CreateOrderGuest :one
INSERT INTO order_guests (store_id, order_id, customer_id, name)
VALUES (@store_id, @order_id, nullif(@customer::bigint, 0), @name)
RETURNING id;

-- name: CreateOrderItem :one
INSERT INTO order_items (store_id, order_id, guest_id, service_id, duration_min, price, business_date, start_min, staff_id, bed_id, is_request)
VALUES (@store_id, @order_id, @guest_id, @service_id, @duration_min, @price, (@date::text)::date, @start_min,
  nullif(@staff::bigint, 0), nullif(@bed::bigint, 0), @is_request)
RETURNING id;

-- name: AddOrderAddon :exec
INSERT INTO order_item_addons (store_id, item_id, addon_id, option_id, name, price, commission)
VALUES (@store_id, @item_id, @addon_id, @option_id, @name, @price, @commission);

-- name: DeleteOrderAddons :exec
DELETE FROM order_item_addons WHERE item_id = @item_id AND store_id = @store_id;

-- name: LockOrder :one
SELECT order_no, status, to_char(business_date, 'YYYY-MM-DD')::text AS date, tip, pay_note,
  coalesce(receipt_no, '')::text AS receipt_no
FROM orders WHERE id = @id AND store_id = @store_id FOR UPDATE;

-- name: GetOrderItem :one
SELECT service_id, duration_min, start_min, coalesce(staff_id, 0)::bigint AS staff, coalesce(bed_id, 0)::bigint AS bed, is_request
FROM order_items WHERE id = @id AND order_id = @order_id AND store_id = @store_id;

-- name: MoveOrderItem :exec
-- a different therapist drops the frozen rates; SnapshotCommission takes the new ones
UPDATE order_items SET start_min = @start_min, staff_id = nullif(@staff::bigint, 0), bed_id = nullif(@bed::bigint, 0), is_request = @is_request,
  commission = CASE WHEN staff_id IS NOT DISTINCT FROM nullif(@staff::bigint, 0) THEN commission END,
  request_fee = CASE WHEN staff_id IS NOT DISTINCT FROM nullif(@staff::bigint, 0) THEN request_fee END
WHERE id = @id AND store_id = @store_id;

-- name: CountUnassigned :one
SELECT count(*) FROM order_items WHERE order_id = @order_id AND store_id = @store_id AND staff_id IS NULL;

-- name: SetOrderStatus :exec
UPDATE orders SET status = @status, cancel_reason = @cancel_reason, updated_at = now(), updated_by = @actor
WHERE id = @id AND store_id = @store_id;

-- name: SetOrderLive :exec
UPDATE order_items SET live = @live WHERE order_id = @order_id AND store_id = @store_id;

-- name: GetChannelForOrder :one
SELECT name, kind, active FROM channels WHERE id = @id AND store_id = @store_id;

-- name: GetStaffForOrder :one
SELECT s.nickname, s.active, s.all_services,
  EXISTS (SELECT 1 FROM staff_skills k WHERE k.staff_id = s.id AND k.service_id = @service_id) AS has_skill
FROM staff s WHERE s.id = @id AND s.store_id = @store_id;

-- name: GetBedForOrder :one
SELECT b.name, b.kind, (b.active AND r.active AND f.active)::bool AS live
FROM beds b JOIN rooms r ON r.id = b.room_id JOIN floors f ON f.id = r.floor_id
WHERE b.id = @id AND b.store_id = @store_id;

-- name: GetServiceForOrder :one
SELECT s.name, s.group_id, s.bed_kinds, s.active, coalesce(v.price, -1)::bigint AS price
FROM services s LEFT JOIN service_variants v ON v.service_id = s.id AND v.duration_min = @duration_min
WHERE s.id = @id AND s.store_id = @store_id;

-- name: GetAddonForOrder :one
SELECT a.name AS addon_name, o.name AS option_name, o.price, o.commission
FROM addon_options o
JOIN addons a ON a.id = o.addon_id
JOIN addon_groups g ON g.addon_id = a.id AND g.group_id = @group_id
WHERE o.id = @option_id AND a.id = @addon_id AND a.store_id = @store_id AND a.active;

-- name: HasBrokenBooking :one
SELECT EXISTS (
  SELECT 1
  FROM order_items i
  JOIN orders o ON o.id = i.order_id AND o.status IN ('booked', 'in_service')
  JOIN services sv ON sv.id = i.service_id
  LEFT JOIN beds b ON b.id = i.bed_id
  LEFT JOIN rooms r ON r.id = b.room_id
  LEFT JOIN floors f ON f.id = r.floor_id
  LEFT JOIN staff s ON s.id = i.staff_id
  WHERE i.store_id = @store_id AND i.business_date >= (@today::text)::date AND (
    (b.id IS NOT NULL AND (NOT (b.active AND r.active AND f.active) OR NOT b.kind = ANY(sv.bed_kinds)))
    OR (s.id IS NOT NULL AND (NOT s.active OR (NOT s.all_services AND NOT EXISTS (SELECT 1 FROM staff_skills k WHERE k.staff_id = s.id AND k.service_id = i.service_id))))
  )
)::bool;

-- name: HasInactiveStaffAtWork :one
SELECT EXISTS (
  SELECT 1 FROM attendance a JOIN staff s ON s.id = a.staff_id
  WHERE a.store_id = @store_id AND a.work_date = (@today::text)::date AND a.ended_at IS NULL AND NOT s.active
)::bool;

-- name: ListPayments :many
SELECT p.id, p.order_id, p.method, coalesce(p.channel_id, 0)::bigint AS channel, p.amount,
  to_char(p.paid_at AT TIME ZONE 'Asia/Bangkok', 'YYYY-MM-DD')::text AS date,
  (extract(hour FROM p.paid_at AT TIME ZONE 'Asia/Bangkok') * 60 + extract(minute FROM p.paid_at AT TIME ZONE 'Asia/Bangkok'))::int AS at
FROM payments p JOIN orders o ON o.id = p.order_id
WHERE p.store_id = @store_id AND o.business_date >= (@from_date::text)::date AND (@only_id::bigint = 0 OR o.id = @only_id::bigint)
ORDER BY p.id;

-- name: SumItemPrices :one
SELECT coalesce(sum(i.price + coalesce((SELECT sum(a.price) FROM order_item_addons a WHERE a.item_id = i.id), 0)), 0)::bigint AS total,
  coalesce(min(i.start_min), 0)::int AS first_start
FROM order_items i WHERE i.order_id = @order_id AND i.store_id = @store_id;

-- name: SumPayments :one
SELECT coalesce(sum(amount), 0)::bigint FROM payments WHERE order_id = @order_id AND store_id = @store_id;

-- name: AddPayment :exec
INSERT INTO payments (store_id, order_id, shift_id, method, channel_id, amount, paid_at, created_by)
VALUES (@store_id, @order_id, @shift_id, @method, nullif(@channel::bigint, 0), @amount, @paid_at, @actor);

-- name: SettleOrder :exec
UPDATE orders SET tip = tip + @tip::bigint, pay_note = @pay_note, receipt_no = nullif(@receipt_no::text, ''), updated_at = now(), updated_by = @actor
WHERE id = @id AND store_id = @store_id;

-- name: GetPayChannelForPayment :one
SELECT method, active, name FROM pay_channels WHERE id = @id AND store_id = @store_id;

-- name: HasActiveCardChannel :one
SELECT EXISTS (SELECT 1 FROM pay_channels WHERE store_id = @store_id AND method = 'card' AND active)::bool;

-- name: SnapshotCommission :exec
-- freeze the rates of a job the first time it counts; values already frozen stay
UPDATE order_items i SET
  commission = coalesce(i.commission,
    (SELECT r.amount FROM commission_rates r
     JOIN stores st ON st.id = r.store_id
     LEFT JOIN staff f ON f.id = i.staff_id
     WHERE r.variant_id = v.id AND (
       (st.commission_mode = 'type' AND r.staff_type_id = f.type_id)
       OR (st.commission_mode = 'staff' AND r.staff_id = i.staff_id))),
    v.commission),
  request_fee = coalesce(i.request_fee, (SELECT t.request_fee FROM staff f JOIN staff_types t ON t.id = f.type_id WHERE f.id = i.staff_id))
FROM service_variants v
WHERE v.service_id = i.service_id AND v.duration_min = i.duration_min AND i.staff_id IS NOT NULL
  AND i.order_id = @order_id AND i.store_id = @store_id AND (@only_id::bigint = 0 OR i.id = @only_id::bigint);

-- name: ReversePayments :many
INSERT INTO payments (store_id, order_id, shift_id, method, channel_id, amount, paid_at, refund_of_id, created_by)
SELECT p.store_id, p.order_id, @shift_id::bigint, p.method, p.channel_id, -p.amount, now(), p.id, @actor::bigint
FROM payments p
WHERE p.store_id = @store_id AND p.order_id = @order_id AND p.refund_of_id IS NULL
  AND NOT EXISTS (SELECT 1 FROM payments r WHERE r.refund_of_id = p.id)
ORDER BY p.id
RETURNING method, amount;

-- name: AddRefund :exec
INSERT INTO refunds (store_id, order_id, receipt_no, amount, reason, created_by)
VALUES (@store_id, @order_id, nullif(@receipt_no::text, ''), @amount, @reason, @actor);

-- name: ListRefunds :many
SELECT r.id, r.order_id, coalesce(r.receipt_no, '')::text AS receipt_no, r.amount, r.reason,
  to_char(r.created_at AT TIME ZONE 'Asia/Bangkok', 'YYYY-MM-DD')::text AS date,
  (extract(hour FROM r.created_at AT TIME ZONE 'Asia/Bangkok') * 60 + extract(minute FROM r.created_at AT TIME ZONE 'Asia/Bangkok'))::int AS at
FROM refunds r JOIN orders o ON o.id = r.order_id
WHERE r.store_id = @store_id AND o.business_date >= (@from_date::text)::date AND (@only_id::bigint = 0 OR o.id = @only_id::bigint)
ORDER BY r.id;
