-- +goose Up
-- ประกันมือจำ ณ ตอนเข้างาน ค่ารีเควสจำพร้อมค่ามือ: แก้ตั้งค่าทีหลังไม่ย้อนกระทบ
ALTER TABLE attendance ADD COLUMN guarantee bigint NOT NULL DEFAULT 0 CHECK (guarantee >= 0);
UPDATE attendance a SET guarantee = t.guarantee
FROM staff s JOIN staff_types t ON t.id = s.type_id WHERE s.id = a.staff_id;

ALTER TABLE order_items ADD COLUMN request_fee bigint;
-- งานเดิมที่นับค่ามือแล้ว: เติมด้วยอัตราปัจจุบัน
UPDATE order_items i SET
  commission = coalesce(i.commission,
    (SELECT r.amount FROM commission_rates r JOIN stores st ON st.id = r.store_id
     WHERE r.variant_id = v.id AND ((st.commission_mode = 'type' AND r.staff_type_id = f.type_id)
       OR (st.commission_mode = 'staff' AND r.staff_id = f.id))),
    v.commission),
  request_fee = t.request_fee
FROM orders o, staff f, staff_types t, service_variants v
WHERE o.id = i.order_id AND f.id = i.staff_id AND t.id = f.type_id
  AND v.service_id = i.service_id AND v.duration_min = i.duration_min
  AND (o.status IN ('in_service', 'completed') OR (o.status = 'booked' AND o.receipt_no IS NOT NULL));

-- รอบเคลียร์ค่ามือ หนึ่งรอบต่อหมอหนึ่งคน; ยกเลิกรอบ = ลง voided_at ไม่ลบ
CREATE TABLE wage_clears (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id   bigint NOT NULL,
  staff_id   bigint NOT NULL,
  until_date date NOT NULL,
  total      bigint NOT NULL CHECK (total > 0),
  cleared_at timestamptz NOT NULL DEFAULT now(),
  cleared_by bigint NOT NULL,
  voided_at  timestamptz,
  voided_by  bigint,
  CONSTRAINT wage_clears_staff_fk FOREIGN KEY (staff_id, store_id) REFERENCES staff (id, store_id)
);
CREATE INDEX ON wage_clears (store_id, staff_id);

-- amount = ส่วนที่จ่ายในรอบนั้นของวันนั้น (ติดลบได้ ถ้ายกเลิกงานหลังเคยจ่าย)
CREATE TABLE wage_clear_days (
  clear_id  bigint NOT NULL REFERENCES wage_clears ON DELETE CASCADE,
  work_date date NOT NULL,
  amount    bigint NOT NULL,
  PRIMARY KEY (clear_id, work_date)
);
