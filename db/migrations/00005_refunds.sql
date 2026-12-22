-- +goose Up
-- คืนเงิน = แถว payments ติดลบที่ชี้กลับแถวเดิม (คืนได้แถวละครั้ง); ของเดิมไม่ถูกลบ
ALTER TABLE payments
  ADD COLUMN refund_of_id bigint REFERENCES payments,
  DROP CONSTRAINT payments_amount_check,
  ADD CONSTRAINT payments_amount_check CHECK (CASE WHEN refund_of_id IS NULL THEN amount > 0 ELSE amount < 0 END);
CREATE UNIQUE INDEX payments_refund_of_key ON payments (refund_of_id);

ALTER TABLE cash_entries
  DROP CONSTRAINT cash_entries_kind_check,
  ADD CONSTRAINT cash_entries_kind_check CHECK (kind IN ('in', 'out', 'order', 'tip', 'refund'));

-- เก็บเลขใบเสร็จที่ยกเลิกไว้ (ยกเลิก ไม่ลบ)
CREATE TABLE refunds (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id   bigint NOT NULL,
  order_id   bigint NOT NULL,
  receipt_no text,
  amount     bigint NOT NULL CHECK (amount >= 0),
  reason     text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  created_by bigint NOT NULL,
  FOREIGN KEY (order_id, store_id) REFERENCES orders (id, store_id)
);
CREATE INDEX ON refunds (order_id);
