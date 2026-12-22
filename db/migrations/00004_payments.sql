-- +goose Up
ALTER TABLE pay_channels ADD CONSTRAINT pay_channels_id_store_key UNIQUE (id, store_id);

ALTER TABLE orders
  ADD COLUMN tip bigint NOT NULL DEFAULT 0 CHECK (tip >= 0),
  ADD COLUMN pay_note text NOT NULL DEFAULT '',
  -- ออกตอนจ่ายครบ
  ADD COLUMN receipt_no text;
CREATE UNIQUE INDEX orders_receipt_key ON orders (store_id, receipt_no) WHERE receipt_no IS NOT NULL;

-- ค่ามือของบริการ ณ ตอนจ่ายครบ (ไม่รวมบริการเสริม ซึ่งเก็บสำเนาไว้แล้ว)
ALTER TABLE order_items ADD COLUMN commission bigint;

CREATE TABLE cashier_shifts (
  id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id       bigint NOT NULL REFERENCES stores,
  shift_no       text NOT NULL,
  business_date  date NOT NULL,
  opened_at      timestamptz NOT NULL DEFAULT now(),
  opened_by      bigint NOT NULL,
  open_counted   bigint NOT NULL CHECK (open_counted >= 0),
  open_note      text NOT NULL DEFAULT '',
  closed_at      timestamptz,
  closed_by      bigint,
  close_expected bigint,
  close_counted  bigint CHECK (close_counted >= 0),
  close_note     text NOT NULL DEFAULT '',
  UNIQUE (id, store_id),
  UNIQUE (store_id, shift_no)
);
-- ร้านเปิดได้ครั้งละหนึ่งกะ
CREATE UNIQUE INDEX cashier_shifts_open_key ON cashier_shifts (store_id) WHERE closed_at IS NULL;

CREATE TABLE cash_entries (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id   bigint NOT NULL,
  shift_id   bigint NOT NULL,
  kind       text NOT NULL CHECK (kind IN ('in', 'out', 'order', 'tip')),
  category   text NOT NULL,
  amount     bigint NOT NULL,
  note       text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  created_by bigint NOT NULL,
  FOREIGN KEY (shift_id, store_id) REFERENCES cashier_shifts (id, store_id)
);
CREATE INDEX ON cash_entries (shift_id);

-- paid_at = เวลาที่ใช้ในรายงาน (ร้านตั้งให้ลงเวลาตามคิวได้), recorded_at = เวลาที่กดจริง
CREATE TABLE payments (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id    bigint NOT NULL,
  order_id    bigint NOT NULL,
  shift_id    bigint NOT NULL,
  method      text NOT NULL CHECK (method IN ('cash', 'transfer', 'card', 'ewallet')),
  channel_id  bigint,
  amount      bigint NOT NULL CHECK (amount > 0),
  paid_at     timestamptz NOT NULL,
  recorded_at timestamptz NOT NULL DEFAULT now(),
  created_by  bigint NOT NULL,
  FOREIGN KEY (order_id, store_id) REFERENCES orders (id, store_id),
  FOREIGN KEY (shift_id, store_id) REFERENCES cashier_shifts (id, store_id),
  CONSTRAINT payments_channel_fk FOREIGN KEY (channel_id, store_id) REFERENCES pay_channels (id, store_id)
);
CREATE INDEX ON payments (order_id);
