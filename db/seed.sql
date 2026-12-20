-- ชุดตัวอย่าง (ตาม mock เดิมของหน้าเว็บ) สำหรับลองใช้ ไม่ใช่ข้อมูลจริงของร้าน
-- ร้านเดียว จึงอ้างกันด้วยชื่อได้; เงินเป็นสตางค์

INSERT INTO floors (store_id, name, active)
SELECT s.id, v.name, true FROM stores s, (VALUES ('ชั้น 1'), ('ชั้น 2')) v(name)
ON CONFLICT DO NOTHING;

INSERT INTO rooms (store_id, floor_id, name, code, color, private, active)
SELECT f.store_id, f.id, v.name, v.code, v.color, v.private, true
FROM (VALUES
  ('ชั้น 1', 'ห้อง A', 'A', '#2563eb', false),
  ('ชั้น 1', 'ห้อง B', 'B', '#16a34a', false),
  ('ชั้น 1', 'โซนนวดเท้า', 'F', '#ca8a04', false),
  ('ชั้น 2', 'ห้องคู่ C', 'C', '#7c3aed', true)
) v(floor, name, code, color, private)
JOIN floors f ON f.name = v.floor
ORDER BY f.id, v.code;

INSERT INTO beds (store_id, room_id, name, code, kind, active)
SELECT r.store_id, r.id, v.name, v.name, v.kind, true
FROM (VALUES ('A', 'A1', 'bed'), ('A', 'A2', 'bed'), ('B', 'B1', 'bed'), ('B', 'B2', 'bed'), ('C', 'C1', 'bed'), ('C', 'C2', 'bed'),
  ('F', 'F1', 'chair'), ('F', 'F2', 'chair'), ('F', 'F3', 'chair')) v(room, name, kind)
JOIN rooms r ON r.code = v.room
ORDER BY v.name;

INSERT INTO service_groups (store_id, name, active, sort)
SELECT s.id, v.name, true, v.sort FROM stores s, (VALUES ('Massage', 1), ('Oil Massage', 2), ('Foot', 3)) v(name, sort)
ON CONFLICT DO NOTHING;

INSERT INTO services (store_id, group_id, name, short, name_en, bed_kinds, active, sort)
SELECT g.store_id, g.id, v.name, v.short, v.name_en, v.kinds::text[], true, v.sort
FROM (VALUES
  ('Massage', 'นวดไทย', 'นวดไทย', 'Thai Massage', '{bed}', 1),
  ('Oil Massage', 'นวดน้ำมันอโรมา', 'อโรมา', 'Aroma Oil Massage', '{bed}', 2),
  ('Foot', 'นวดเท้า', 'นวดเท้า', 'Foot Massage', '{chair}', 3),
  ('Massage', 'นวดคอ บ่า ไหล่', 'คอบ่าไหล่', 'Neck, Shoulder & Back Massage', '{bed,chair}', 4),
  ('Massage', 'นวดประคบสมุนไพร', 'ประคบ', 'Herbal Compress Massage', '{bed}', 5)
) v(grp, name, short, name_en, kinds, sort)
JOIN service_groups g ON g.name = v.grp
ORDER BY v.sort;

INSERT INTO service_variants (store_id, service_id, duration_min, price, cost, commission)
SELECT s.store_id, s.id, v.minutes, v.price, 0, v.commission
FROM (VALUES
  ('นวดไทย', 60, 40000, 12000), ('นวดไทย', 90, 55000, 18000), ('นวดไทย', 120, 70000, 24000),
  ('นวดน้ำมันอโรมา', 60, 70000, 18000), ('นวดน้ำมันอโรมา', 90, 95000, 27000), ('นวดน้ำมันอโรมา', 120, 120000, 36000),
  ('นวดเท้า', 30, 25000, 7000), ('นวดเท้า', 60, 40000, 14000),
  ('นวดคอ บ่า ไหล่', 30, 25000, 7000), ('นวดคอ บ่า ไหล่', 60, 40000, 14000),
  ('นวดประคบสมุนไพร', 90, 80000, 24000)
) v(name, minutes, price, commission)
JOIN services s ON s.name = v.name
ORDER BY s.sort, v.minutes;

INSERT INTO staff_types (store_id, name, request_fee, guarantee)
SELECT s.id, v.name, 0, v.guarantee FROM stores s, (VALUES ('ประจำ', 40000), ('รายวัน', 0), ('ชั่วคราว', 0)) v(name, guarantee)
ON CONFLICT DO NOTHING;

INSERT INTO staff (store_id, type_id, nickname, work_days, all_services, active)
SELECT t.store_id, t.id, v.nickname, '{0,1,2,3,4,5,6}', true, v.active
FROM (VALUES (1, 'ฝน', 'ประจำ', true), (2, 'แก้ว', 'ประจำ', true), (3, 'นก', 'ประจำ', true), (4, 'ต่าย', 'รายวัน', true),
  (5, 'เอ๋', 'รายวัน', true), (6, 'จอย', 'ประจำ', true), (7, 'ปุ้ย', 'รายวัน', true), (8, 'เมย์', 'ประจำ', false)) v(ord, nickname, type, active)
JOIN staff_types t ON t.name = v.type
ORDER BY v.ord
ON CONFLICT DO NOTHING;

INSERT INTO channels (store_id, name, kind, active)
SELECT s.id, v.name, v.kind, true FROM stores s, (VALUES ('โทรศัพท์', 'booking'), ('LINE', 'booking'), ('อีเมล', 'booking'),
  ('เว็บไซต์', 'booking'), ('Facebook Messenger', 'booking'), ('จองกับหน้าร้าน', 'booking'),
  ('Klook', 'agency'), ('Gowabi', 'agency'), ('Traveloka', 'agency')) v(name, kind)
ON CONFLICT DO NOTHING;

INSERT INTO pay_channels (store_id, method, name, active)
SELECT s.id, v.method, v.name, true FROM stores s, (VALUES ('card', 'Visa'), ('card', 'Master Card'), ('card', 'JCB'), ('card', 'Union Pay'),
  ('ewallet', 'TrueMoney'), ('ewallet', 'WeChat'), ('ewallet', 'AliPay'), ('ewallet', 'LINE Pay'), ('ewallet', 'Rabbit LINE Pay'), ('ewallet', 'ShopeePay')) v(method, name)
ON CONFLICT DO NOTHING;

INSERT INTO addons (store_id, name, active) SELECT id, 'ยาหม่อง', true FROM stores;
INSERT INTO addon_options (store_id, addon_id, name, price, commission, sort)
SELECT store_id, id, 'ยาหม่อง', 3000, 0, 1 FROM addons WHERE name = 'ยาหม่อง';
INSERT INTO addon_groups (store_id, addon_id, group_id)
SELECT a.store_id, a.id, g.id FROM addons a JOIN service_groups g ON g.name = 'Massage' WHERE a.name = 'ยาหม่อง';

INSERT INTO customer_options (store_id, kind, name, active)
SELECT s.id, v.kind, v.name, true FROM stores s, (VALUES
  ('nationality', 'ไทย'), ('nationality', 'จีน'), ('nationality', 'ญี่ปุ่น'), ('nationality', 'เกาหลี'), ('nationality', 'อินเดีย'), ('nationality', 'รัสเซีย'),
  ('nationality', 'อเมริกัน'), ('nationality', 'อังกฤษ'), ('nationality', 'เยอรมัน'), ('nationality', 'ฝรั่งเศส'), ('nationality', 'อื่น ๆ'),
  ('occupation', 'พนักงานบริษัท'), ('occupation', 'ธุรกิจส่วนตัว'), ('occupation', 'ข้าราชการ'), ('occupation', 'นักเรียน/นักศึกษา'), ('occupation', 'เกษียณ'), ('occupation', 'อื่น ๆ')
) v(kind, name)
ON CONFLICT DO NOTHING;
