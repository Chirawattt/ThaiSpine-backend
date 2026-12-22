-- name: LockOpenShift :one
SELECT id, shift_no, open_counted FROM cashier_shifts WHERE store_id = @store_id AND closed_at IS NULL FOR UPDATE;

-- name: CreateShift :exec
INSERT INTO cashier_shifts (store_id, shift_no, business_date, open_counted, open_note, opened_by)
VALUES (@store_id, @shift_no, (@date::text)::date, @open_counted, @open_note, @actor);

-- name: CloseShift :exec
UPDATE cashier_shifts SET closed_at = now(), closed_by = @actor::bigint, close_expected = @close_expected::bigint,
  close_counted = @close_counted::bigint, close_note = @close_note
WHERE id = @id AND store_id = @store_id;

-- name: SumCash :one
SELECT coalesce(sum(amount), 0)::bigint FROM cash_entries WHERE shift_id = @shift_id AND store_id = @store_id;

-- name: AddCashEntry :exec
INSERT INTO cash_entries (store_id, shift_id, kind, category, amount, note, created_by)
VALUES (@store_id, @shift_id, @kind, @category, @amount, @note, @actor);

-- name: ListShifts :many
SELECT id, shift_no, to_char(business_date, 'YYYY-MM-DD')::text AS date,
  (extract(hour FROM opened_at AT TIME ZONE 'Asia/Bangkok') * 60 + extract(minute FROM opened_at AT TIME ZONE 'Asia/Bangkok'))::int AS opened,
  open_counted, open_note, (closed_at IS NOT NULL)::bool AS closed,
  coalesce(extract(hour FROM closed_at AT TIME ZONE 'Asia/Bangkok') * 60 + extract(minute FROM closed_at AT TIME ZONE 'Asia/Bangkok'), 0)::int AS closed_min,
  coalesce(close_expected, 0)::bigint AS close_expected, coalesce(close_counted, 0)::bigint AS close_counted, close_note
FROM cashier_shifts
WHERE store_id = @store_id AND (closed_at IS NOT NULL) = @closed::bool
ORDER BY id;

-- name: ListCashEntries :many
SELECT e.id, e.shift_id, e.kind, e.category, e.amount, e.note,
  (extract(hour FROM e.created_at AT TIME ZONE 'Asia/Bangkok') * 60 + extract(minute FROM e.created_at AT TIME ZONE 'Asia/Bangkok'))::int AS at
FROM cash_entries e JOIN cashier_shifts s ON s.id = e.shift_id
WHERE e.store_id = @store_id AND (s.closed_at IS NOT NULL) = @closed::bool
ORDER BY e.id;

-- name: LastClose :one
SELECT coalesce((SELECT close_counted FROM cashier_shifts WHERE store_id = @store_id AND closed_at IS NOT NULL ORDER BY closed_at DESC, id DESC LIMIT 1), 0)::bigint;
