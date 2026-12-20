-- +goose Up
CREATE TABLE stores (
  id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  code            text NOT NULL UNIQUE,
  name            text NOT NULL,
  branch          text NOT NULL DEFAULT '',
  email           text NOT NULL DEFAULT '',
  phone           text NOT NULL DEFAULT '',
  facebook        text NOT NULL DEFAULT '',
  line_id         text NOT NULL DEFAULT '',
  address         text NOT NULL DEFAULT '',
  settings        jsonb NOT NULL,
  receipt         jsonb NOT NULL,
  commission_mode text NOT NULL DEFAULT 'all' CHECK (commission_mode IN ('all', 'type', 'staff')),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now()
);

-- weekday 0 = อาทิตย์ (ตาม Shop.hours); นาทีจากเที่ยงคืน, 24:00 = 1440
CREATE TABLE store_hours (
  store_id bigint NOT NULL REFERENCES stores ON DELETE CASCADE,
  weekday  smallint NOT NULL CHECK (weekday BETWEEN 0 AND 6),
  is_open  boolean NOT NULL,
  from_min int NOT NULL CHECK (from_min BETWEEN 0 AND 1440),
  to_min   int NOT NULL CHECK (to_min BETWEEN 0 AND 1440),
  PRIMARY KEY (store_id, weekday),
  CHECK (NOT is_open OR to_min > from_min)
);

CREATE TABLE users (
  id                    bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id              bigint NOT NULL REFERENCES stores,
  user_id               text NOT NULL,
  email                 text NOT NULL,
  phone                 text NOT NULL,
  first_name            text NOT NULL,
  last_name             text NOT NULL,
  role                  text NOT NULL CHECK (role IN ('owner', 'manager', 'staff')),
  active                boolean NOT NULL,
  photo                 text NOT NULL DEFAULT '',
  password_hash         text NOT NULL,
  pin_hash              text NOT NULL,
  password_failed       int NOT NULL DEFAULT 0,
  password_locked_until timestamptz,
  pin_failed            int NOT NULL DEFAULT 0,
  pin_locked_until      timestamptz,
  created_at            timestamptz NOT NULL DEFAULT now(),
  created_by            bigint NOT NULL DEFAULT 0,
  updated_at            timestamptz NOT NULL DEFAULT now(),
  updated_by            bigint NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX users_user_id_key ON users (lower(user_id));
CREATE UNIQUE INDEX users_email_key ON users (lower(email));
CREATE UNIQUE INDEX users_phone_key ON users (phone);

CREATE TABLE sessions (
  token_hash bytea PRIMARY KEY,
  user_id    bigint NOT NULL REFERENCES users ON DELETE CASCADE,
  remember   boolean NOT NULL,
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE audit_log (
  id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id      bigint NOT NULL,
  entity        text NOT NULL,
  entity_id     bigint NOT NULL,
  action        text NOT NULL,
  actor_user_id bigint NOT NULL,
  at            timestamptz NOT NULL DEFAULT now(),
  diff          jsonb
);
CREATE INDEX ON audit_log (store_id, entity, entity_id, at DESC);

CREATE TABLE floors (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id   bigint NOT NULL REFERENCES stores,
  name       text NOT NULL,
  active     boolean NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  created_by bigint NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT now(),
  updated_by bigint NOT NULL DEFAULT 0,
  UNIQUE (id, store_id)
);
CREATE UNIQUE INDEX floors_name_key ON floors (store_id, name);

CREATE TABLE rooms (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id   bigint NOT NULL REFERENCES stores,
  floor_id   bigint NOT NULL,
  name       text NOT NULL,
  code       text NOT NULL,
  color      text NOT NULL DEFAULT '',
  private    boolean NOT NULL,
  active     boolean NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  created_by bigint NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT now(),
  updated_by bigint NOT NULL DEFAULT 0,
  UNIQUE (id, store_id),
  CONSTRAINT rooms_floor_fk FOREIGN KEY (floor_id, store_id) REFERENCES floors (id, store_id)
);
CREATE UNIQUE INDEX rooms_name_key ON rooms (floor_id, name);
CREATE UNIQUE INDEX rooms_code_key ON rooms (store_id, code);

CREATE TABLE beds (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id   bigint NOT NULL REFERENCES stores,
  room_id    bigint NOT NULL,
  name       text NOT NULL,
  code       text NOT NULL,
  kind       text NOT NULL CHECK (kind IN ('bed', 'chair')),
  active     boolean NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  created_by bigint NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT now(),
  updated_by bigint NOT NULL DEFAULT 0,
  CONSTRAINT beds_room_fk FOREIGN KEY (room_id, store_id) REFERENCES rooms (id, store_id)
);
CREATE UNIQUE INDEX beds_name_key ON beds (store_id, name);
CREATE UNIQUE INDEX beds_code_key ON beds (store_id, code);

CREATE TABLE service_groups (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id   bigint NOT NULL REFERENCES stores,
  name       text NOT NULL,
  sort       int NOT NULL,
  active     boolean NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  created_by bigint NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT now(),
  updated_by bigint NOT NULL DEFAULT 0,
  UNIQUE (id, store_id)
);
CREATE UNIQUE INDEX service_groups_name_key ON service_groups (store_id, lower(name));

CREATE TABLE services (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id   bigint NOT NULL REFERENCES stores,
  group_id   bigint NOT NULL,
  name       text NOT NULL,
  short      text NOT NULL,
  name_en    text NOT NULL,
  bed_kinds  text[] NOT NULL CHECK (cardinality(bed_kinds) > 0 AND bed_kinds <@ ARRAY['bed', 'chair']),
  active     boolean NOT NULL,
  sort       int NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  created_by bigint NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT now(),
  updated_by bigint NOT NULL DEFAULT 0,
  UNIQUE (id, store_id),
  CONSTRAINT services_group_fk FOREIGN KEY (group_id, store_id) REFERENCES service_groups (id, store_id)
);

CREATE TABLE service_variants (
  id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id     bigint NOT NULL REFERENCES stores,
  service_id   bigint NOT NULL,
  duration_min int NOT NULL CHECK (duration_min > 0),
  price        bigint NOT NULL CHECK (price >= 0),
  cost         bigint NOT NULL CHECK (cost >= 0),
  commission   bigint NOT NULL CHECK (commission >= 0),
  UNIQUE (service_id, duration_min),
  FOREIGN KEY (service_id, store_id) REFERENCES services (id, store_id) ON DELETE CASCADE
);

-- ประเภทหมอกับหมอใช้เลขรันชุดเดียวกัน: คีย์ค่ามือของหน้าจอ `บริการ|นาที|ประเภทหรือหมอ` จะได้ไม่ชนกัน
CREATE SEQUENCE staff_ref_seq;

CREATE TABLE staff_types (
  id          bigint PRIMARY KEY DEFAULT nextval('staff_ref_seq'),
  store_id    bigint NOT NULL REFERENCES stores,
  name        text NOT NULL,
  request_fee bigint NOT NULL CHECK (request_fee >= 0),
  guarantee   bigint NOT NULL CHECK (guarantee >= 0),
  created_at  timestamptz NOT NULL DEFAULT now(),
  created_by  bigint NOT NULL DEFAULT 0,
  updated_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  bigint NOT NULL DEFAULT 0,
  UNIQUE (id, store_id)
);
CREATE UNIQUE INDEX staff_types_name_key ON staff_types (store_id, name);

-- work_days 0 = จันทร์ (ตาม Staff.workDays) ต่างจาก store_hours.weekday
CREATE TABLE staff (
  id           bigint PRIMARY KEY DEFAULT nextval('staff_ref_seq'),
  store_id     bigint NOT NULL REFERENCES stores,
  type_id      bigint NOT NULL,
  nickname     text NOT NULL,
  first_name   text NOT NULL DEFAULT '',
  last_name    text NOT NULL DEFAULT '',
  phone        text NOT NULL DEFAULT '',
  email        text NOT NULL DEFAULT '',
  gender       text NOT NULL DEFAULT '' CHECK (gender IN ('', 'female', 'male', 'other')),
  photo        text NOT NULL DEFAULT '',
  work_days    smallint[] NOT NULL CHECK (cardinality(work_days) > 0 AND work_days <@ ARRAY[0, 1, 2, 3, 4, 5, 6]::smallint[]),
  all_services boolean NOT NULL,
  active       boolean NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  created_by   bigint NOT NULL DEFAULT 0,
  updated_at   timestamptz NOT NULL DEFAULT now(),
  updated_by   bigint NOT NULL DEFAULT 0,
  UNIQUE (id, store_id),
  CONSTRAINT staff_type_fk FOREIGN KEY (type_id, store_id) REFERENCES staff_types (id, store_id)
);
CREATE UNIQUE INDEX staff_nickname_key ON staff (store_id, nickname);

CREATE TABLE staff_skills (
  store_id   bigint NOT NULL,
  staff_id   bigint NOT NULL,
  service_id bigint NOT NULL,
  PRIMARY KEY (staff_id, service_id),
  FOREIGN KEY (staff_id, store_id) REFERENCES staff (id, store_id) ON DELETE CASCADE,
  CONSTRAINT staff_skills_service_fk FOREIGN KEY (service_id, store_id) REFERENCES services (id, store_id) ON DELETE CASCADE
);

CREATE TABLE commission_rates (
  store_id      bigint NOT NULL REFERENCES stores,
  variant_id    bigint NOT NULL REFERENCES service_variants ON DELETE CASCADE,
  staff_type_id bigint REFERENCES staff_types ON DELETE CASCADE,
  staff_id      bigint REFERENCES staff ON DELETE CASCADE,
  amount        bigint NOT NULL CHECK (amount >= 0),
  CHECK (num_nonnulls(staff_type_id, staff_id) = 1),
  UNIQUE (variant_id, staff_type_id),
  UNIQUE (variant_id, staff_id)
);

CREATE TABLE channels (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id   bigint NOT NULL REFERENCES stores,
  name       text NOT NULL,
  kind       text NOT NULL CHECK (kind IN ('walkin', 'booking', 'agency')),
  active     boolean NOT NULL,
  commission double precision CHECK (commission BETWEEN 0 AND 100),
  pay_day    smallint CHECK (pay_day BETWEEN 1 AND 31),
  created_at timestamptz NOT NULL DEFAULT now(),
  created_by bigint NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT now(),
  updated_by bigint NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX channels_name_key ON channels (store_id, lower(name));
CREATE UNIQUE INDEX channels_walkin_key ON channels (store_id) WHERE kind = 'walkin';

CREATE TABLE pay_channels (
  id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id     bigint NOT NULL REFERENCES stores,
  method       text NOT NULL CHECK (method IN ('card', 'transfer', 'ewallet')),
  name         text NOT NULL,
  active       boolean NOT NULL,
  logo         text NOT NULL DEFAULT '',
  bank         text NOT NULL DEFAULT '',
  account_name text NOT NULL DEFAULT '',
  account_no   text NOT NULL DEFAULT '',
  prompt_pay   text NOT NULL DEFAULT '',
  created_at   timestamptz NOT NULL DEFAULT now(),
  created_by   bigint NOT NULL DEFAULT 0,
  updated_at   timestamptz NOT NULL DEFAULT now(),
  updated_by   bigint NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX pay_channels_name_key ON pay_channels (store_id, method, lower(name)) WHERE method <> 'transfer';
CREATE UNIQUE INDEX pay_channels_account_key ON pay_channels (store_id, regexp_replace(account_no, '[\s-]', '', 'g')) WHERE method = 'transfer';
