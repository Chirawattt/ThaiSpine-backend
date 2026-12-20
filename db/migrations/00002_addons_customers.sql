-- +goose Up
-- เลขรันต่อร้าน เช่น รหัสสมาชิก
CREATE TABLE counters (
  store_id bigint NOT NULL REFERENCES stores,
  key      text NOT NULL,
  value    bigint NOT NULL,
  PRIMARY KEY (store_id, key)
);

CREATE TABLE addons (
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

CREATE TABLE addon_options (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id   bigint NOT NULL,
  addon_id   bigint NOT NULL,
  name       text NOT NULL,
  price      bigint NOT NULL CHECK (price >= 0),
  commission bigint NOT NULL CHECK (commission >= 0),
  sort       int NOT NULL,
  FOREIGN KEY (addon_id, store_id) REFERENCES addons (id, store_id) ON DELETE CASCADE
);

CREATE TABLE addon_groups (
  store_id bigint NOT NULL,
  addon_id bigint NOT NULL,
  group_id bigint NOT NULL,
  PRIMARY KEY (addon_id, group_id),
  FOREIGN KEY (addon_id, store_id) REFERENCES addons (id, store_id) ON DELETE CASCADE,
  CONSTRAINT addon_groups_group_fk FOREIGN KEY (group_id, store_id) REFERENCES service_groups (id, store_id) ON DELETE CASCADE
);

-- สัญชาติ/อาชีพ ที่ร้านตั้งเอง
CREATE TABLE customer_options (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id   bigint NOT NULL REFERENCES stores,
  kind       text NOT NULL CHECK (kind IN ('nationality', 'occupation')),
  name       text NOT NULL,
  active     boolean NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  created_by bigint NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT now(),
  updated_by bigint NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX customer_options_name_key ON customer_options (store_id, kind, name);

CREATE TABLE customers (
  id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id       bigint NOT NULL REFERENCES stores,
  member_code    text NOT NULL,
  nickname       text NOT NULL,
  phone          text NOT NULL DEFAULT '',
  first_name     text NOT NULL DEFAULT '',
  last_name      text NOT NULL DEFAULT '',
  gender         text NOT NULL DEFAULT '' CHECK (gender IN ('', 'female', 'male', 'other')),
  age_range      text NOT NULL DEFAULT '',
  nationality_id bigint CONSTRAINT customers_nationality_fk REFERENCES customer_options,
  occupation_id  bigint CONSTRAINT customers_occupation_fk REFERENCES customer_options,
  birthday       date,
  email          text NOT NULL DEFAULT '',
  tax_id         text NOT NULL DEFAULT '',
  address        text NOT NULL DEFAULT '',
  line_id        text NOT NULL DEFAULT '',
  created_at     timestamptz NOT NULL DEFAULT now(),
  created_by     bigint NOT NULL DEFAULT 0,
  updated_at     timestamptz NOT NULL DEFAULT now(),
  updated_by     bigint NOT NULL DEFAULT 0,
  UNIQUE (id, store_id)
);
CREATE UNIQUE INDEX customers_member_code_key ON customers (store_id, member_code);
CREATE UNIQUE INDEX customers_phone_key ON customers (store_id, regexp_replace(phone, '\D', '', 'g')) WHERE phone <> '';

CREATE TABLE customer_notes (
  id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  store_id    bigint NOT NULL,
  customer_id bigint NOT NULL,
  text        text NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  created_by  bigint NOT NULL DEFAULT 0,
  FOREIGN KEY (customer_id, store_id) REFERENCES customers (id, store_id) ON DELETE CASCADE
);
