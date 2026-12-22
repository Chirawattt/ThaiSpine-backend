-- +goose Up
CREATE EXTENSION IF NOT EXISTS btree_gist;

ALTER TABLE beds ADD CONSTRAINT beds_id_store_key UNIQUE (id, store_id);
ALTER TABLE channels ADD CONSTRAINT channels_id_store_key UNIQUE (id, store_id);

-- แถวละหนึ่งรอบเข้างาน: เก็บประวัติเริ่ม/เลิกไว้คิดประกันมือ
CREATE TABLE attendance (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id   bigint NOT NULL REFERENCES stores,
  staff_id   bigint NOT NULL,
  work_date  date NOT NULL,
  queue_pos  int NOT NULL,
  started_at timestamptz NOT NULL DEFAULT now(),
  started_by bigint NOT NULL,
  ended_at   timestamptz,
  ended_by   bigint,
  CONSTRAINT attendance_staff_fk FOREIGN KEY (staff_id, store_id) REFERENCES staff (id, store_id)
);
CREATE UNIQUE INDEX attendance_open_key ON attendance (staff_id, work_date) WHERE ended_at IS NULL;

CREATE TABLE orders (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id      bigint NOT NULL REFERENCES stores,
  order_no      text NOT NULL,
  business_date date NOT NULL,
  channel_id    bigint NOT NULL,
  agency_ref    text NOT NULL DEFAULT '',
  phone         text NOT NULL DEFAULT '',
  note          text NOT NULL DEFAULT '',
  status        text NOT NULL DEFAULT 'booked' CHECK (status IN ('booked', 'in_service', 'completed', 'no_show', 'cancelled')),
  cancel_reason text NOT NULL DEFAULT '',
  created_at    timestamptz NOT NULL DEFAULT now(),
  created_by    bigint NOT NULL DEFAULT 0,
  updated_at    timestamptz NOT NULL DEFAULT now(),
  updated_by    bigint NOT NULL DEFAULT 0,
  UNIQUE (id, store_id),
  UNIQUE (store_id, order_no),
  CONSTRAINT orders_channel_fk FOREIGN KEY (channel_id, store_id) REFERENCES channels (id, store_id)
);
CREATE INDEX ON orders (store_id, business_date);

CREATE TABLE order_guests (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id    bigint NOT NULL,
  order_id    bigint NOT NULL,
  customer_id bigint,
  name        text NOT NULL,
  UNIQUE (id, store_id),
  FOREIGN KEY (order_id, store_id) REFERENCES orders (id, store_id) ON DELETE CASCADE,
  CONSTRAINT order_guests_customer_fk FOREIGN KEY (customer_id, store_id) REFERENCES customers (id, store_id)
);

-- business_date กับ live (ออเดอร์ไม่ยกเลิก/มา) ซ้ำจาก orders เพราะ exclusion constraint เห็นได้แค่แถวตัวเอง
CREATE TABLE order_items (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id      bigint NOT NULL,
  order_id      bigint NOT NULL,
  guest_id      bigint NOT NULL,
  service_id    bigint NOT NULL,
  duration_min  int NOT NULL CHECK (duration_min > 0),
  price         bigint NOT NULL CHECK (price >= 0),
  business_date date NOT NULL,
  start_min     int NOT NULL CHECK (start_min BETWEEN 0 AND 1440),
  staff_id      bigint,
  bed_id        bigint,
  is_request    boolean NOT NULL,
  live          boolean NOT NULL DEFAULT true,
  UNIQUE (id, store_id),
  FOREIGN KEY (order_id, store_id) REFERENCES orders (id, store_id) ON DELETE CASCADE,
  FOREIGN KEY (guest_id, store_id) REFERENCES order_guests (id, store_id) ON DELETE CASCADE,
  -- กันลบบริการ/ช่วงเวลา/หมอ/เตียงที่มีออเดอร์ใช้อยู่
  CONSTRAINT order_items_variant_fk FOREIGN KEY (service_id, duration_min) REFERENCES service_variants (service_id, duration_min),
  CONSTRAINT order_items_staff_fk FOREIGN KEY (staff_id, store_id) REFERENCES staff (id, store_id),
  CONSTRAINT order_items_bed_fk FOREIGN KEY (bed_id, store_id) REFERENCES beds (id, store_id),
  CONSTRAINT order_items_staff_busy EXCLUDE USING gist (staff_id WITH =, business_date WITH =, int4range(start_min, start_min + duration_min) WITH &&) WHERE (live),
  CONSTRAINT order_items_bed_busy EXCLUDE USING gist (bed_id WITH =, business_date WITH =, int4range(start_min, start_min + duration_min) WITH &&) WHERE (live)
);
CREATE INDEX ON order_items (order_id);

-- สำเนาชื่อ/ราคา/ค่ามือ ณ ตอนเลือก จึงไม่อ้าง addon_options (ลบในตั้งค่าได้)
CREATE TABLE order_item_addons (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id   bigint NOT NULL,
  item_id    bigint NOT NULL,
  addon_id   bigint NOT NULL,
  option_id  bigint NOT NULL,
  name       text NOT NULL,
  price      bigint NOT NULL CHECK (price >= 0),
  commission bigint NOT NULL CHECK (commission >= 0),
  FOREIGN KEY (item_id, store_id) REFERENCES order_items (id, store_id) ON DELETE CASCADE
);
