-- +goose Up
CREATE TYPE user_role     AS ENUM ('admin', 'user');
CREATE TYPE account_kind  AS ENUM ('cash', 'debit', 'savings', 'investment');
CREATE TYPE entry_kind    AS ENUM ('deposit', 'expense', 'transfer', 'adjustment');
CREATE TYPE split_mode    AS ENUM ('fixed', 'ratio');
CREATE TYPE limit_period  AS ENUM ('week', 'month', 'year', 'rolling_days');
CREATE TYPE recur_freq    AS ENUM ('daily', 'weekly', 'monthly', 'yearly');
CREATE TABLE users (
  id            uuid PRIMARY KEY DEFAULT uuidv7(),
  username      text NOT NULL UNIQUE,
  password_hash text,                                -- argon2id PHC string; NULL = OAuth-only user
  role          user_role NOT NULL DEFAULT 'user',
  timezone      text NOT NULL,                       -- IANA, validated in Go
  week_start    smallint NOT NULL DEFAULT 1 CHECK (week_start BETWEEN 0 AND 6), -- 0=Sun, 1=Mon
  created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE sessions (
  id           bytea PRIMARY KEY,                    -- sha256(token); raw token only in cookie
  user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at   timestamptz NOT NULL DEFAULT now(),
  last_seen_at timestamptz NOT NULL DEFAULT now(),
  expires_at   timestamptz NOT NULL,
  user_agent   text NOT NULL DEFAULT '',
  ip           inet
);
CREATE INDEX sessions_user ON sessions (user_id);
CREATE TABLE user_identities (
  id               uuid PRIMARY KEY DEFAULT uuidv7(),
  user_id          uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  provider         text NOT NULL,                    -- goth provider name, e.g. 'google'
  provider_user_id text,                             -- NULL = invited by email, not used yet
  email            text,                             -- lower-case; match key for invites
  created_at       timestamptz NOT NULL DEFAULT now(),
  last_login_at    timestamptz,
  CHECK (provider_user_id IS NOT NULL OR email IS NOT NULL),
  UNIQUE (provider, provider_user_id),
  UNIQUE (user_id, provider)                         -- one identity per provider per user
);
CREATE UNIQUE INDEX user_identities_invite ON user_identities (provider, email)
  WHERE provider_user_id IS NULL;
CREATE INDEX sessions_expires ON sessions (expires_at);
CREATE TABLE currencies (
  code        char(3) PRIMARY KEY,
  name        text NOT NULL,
  minor_units smallint NOT NULL CHECK (minor_units BETWEEN 0 AND 4)
);
-- Currencies are seeded in 00002_currencies.sql.
CREATE TABLE accounts (
  id            uuid PRIMARY KEY DEFAULT uuidv7(),
  user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name          text NOT NULL,
  kind          account_kind NOT NULL DEFAULT 'cash',
  currency_code char(3) NOT NULL REFERENCES currencies(code),
  sort_order    int NOT NULL DEFAULT 0,
  archived_at   timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (user_id, name)
);
CREATE TABLE envelopes (
  id          uuid PRIMARY KEY DEFAULT uuidv7(),
  account_id  uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  name        text NOT NULL,
  color       text NOT NULL DEFAULT 'slate',         -- palette token
  sort_order  int NOT NULL DEFAULT 0,
  archived_at timestamptz,
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (account_id, name),
  UNIQUE (id, account_id)                            -- target for composite FKs
);
CREATE TABLE split_presets (
  id         uuid PRIMARY KEY DEFAULT uuidv7(),
  account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  name       text NOT NULL,
  is_default boolean NOT NULL DEFAULT false,
  UNIQUE (account_id, name)
);
CREATE UNIQUE INDEX split_presets_one_default ON split_presets (account_id) WHERE is_default;
CREATE TABLE split_preset_items (
  preset_id   uuid NOT NULL REFERENCES split_presets(id) ON DELETE CASCADE,
  envelope_id uuid NOT NULL REFERENCES envelopes(id) ON DELETE CASCADE,
  mode        split_mode NOT NULL,
  value       bigint NOT NULL CHECK (value > 0),      -- fixed: minor units; ratio: weight
  position    int NOT NULL,
  PRIMARY KEY (preset_id, envelope_id)
);
CREATE TABLE deposits (
  id           uuid PRIMARY KEY DEFAULT uuidv7(),
  account_id   uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  occurred_on  date NOT NULL,
  amount_minor bigint NOT NULL CHECK (amount_minor > 0),
  note         text NOT NULL DEFAULT '',
  rule         jsonb NOT NULL,                       -- allocation items as entered (for "repeat last")
  created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX deposits_account_date ON deposits (account_id, occurred_on DESC);
CREATE TABLE recurring_expenses (
  id           uuid PRIMARY KEY DEFAULT uuidv7(),
  user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  description  text NOT NULL,
  note         text NOT NULL DEFAULT '',
  freq         recur_freq NOT NULL,
  interval_n   int NOT NULL DEFAULT 1 CHECK (interval_n BETWEEN 1 AND 365),
  start_on     date NOT NULL,
  end_on       date CHECK (end_on IS NULL OR end_on >= start_on),
  next_index   int NOT NULL DEFAULT 0,
  next_run_on  date,                                 -- NULL = finished
  paused       boolean NOT NULL DEFAULT false,
  last_error   text,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX recurring_due ON recurring_expenses (next_run_on)
  WHERE NOT paused AND next_run_on IS NOT NULL;
CREATE TABLE recurring_expense_lines (
  recurring_expense_id uuid NOT NULL REFERENCES recurring_expenses(id) ON DELETE CASCADE,
  envelope_id          uuid NOT NULL REFERENCES envelopes(id) ON DELETE RESTRICT,
  amount_minor         bigint NOT NULL CHECK (amount_minor > 0),
  position             int NOT NULL,
  PRIMARY KEY (recurring_expense_id, envelope_id)
);
CREATE TABLE expenses (
  id                   uuid PRIMARY KEY DEFAULT uuidv7(),
  user_id              uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  occurred_on          date NOT NULL,
  description          text NOT NULL,
  note                 text NOT NULL DEFAULT '',
  recurring_expense_id uuid,
  occurrence_on        date,
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now(),
  -- Plan listed ON DELETE SET NULL (recurring_expense_id, occurrence_on), but Postgres only accepts
  -- FK columns in that list. occurrence_on stays as history when the rule is deleted.
  FOREIGN KEY (recurring_expense_id) REFERENCES recurring_expenses(id)
    ON DELETE SET NULL (recurring_expense_id),                  -- PG 15+ column list
  CHECK (recurring_expense_id IS NULL OR occurrence_on IS NOT NULL),
  UNIQUE (recurring_expense_id, occurrence_on)
);
CREATE INDEX expenses_user_date ON expenses (user_id, occurred_on DESC, id DESC);
CREATE TABLE transfers (
  id               uuid PRIMARY KEY DEFAULT uuidv7(),
  account_id       uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  from_envelope_id uuid NOT NULL,
  to_envelope_id   uuid NOT NULL,
  amount_minor     bigint NOT NULL CHECK (amount_minor > 0),
  occurred_on      date NOT NULL,
  note             text NOT NULL DEFAULT '',
  created_at       timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (from_envelope_id, account_id) REFERENCES envelopes(id, account_id),
  FOREIGN KEY (to_envelope_id,   account_id) REFERENCES envelopes(id, account_id),
  CHECK (from_envelope_id <> to_envelope_id)
);
-- Single source of truth for all balances.
CREATE TABLE ledger_entries (
  id           uuid PRIMARY KEY DEFAULT uuidv7(),
  kind         entry_kind NOT NULL,
  account_id   uuid NOT NULL,
  envelope_id  uuid NOT NULL,
  occurred_on  date NOT NULL,                        -- copy of parent date, updated with parent
  amount_minor bigint NOT NULL CHECK (amount_minor <> 0),
  position     int NOT NULL DEFAULT 0,               -- line order inside the parent
  deposit_id   uuid REFERENCES deposits(id)  ON DELETE CASCADE,
  expense_id   uuid REFERENCES expenses(id)  ON DELETE CASCADE,
  transfer_id  uuid REFERENCES transfers(id) ON DELETE CASCADE,
  note         text NOT NULL DEFAULT '',             -- adjustments only
  created_at   timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (envelope_id, account_id) REFERENCES envelopes(id, account_id),  -- RESTRICT
  CHECK (
       (kind = 'deposit'    AND deposit_id  IS NOT NULL AND expense_id IS NULL AND transfer_id IS NULL AND amount_minor > 0)
    OR (kind = 'expense'    AND expense_id  IS NOT NULL AND deposit_id IS NULL AND transfer_id IS NULL AND amount_minor < 0)
    OR (kind = 'transfer'   AND transfer_id IS NOT NULL AND deposit_id IS NULL AND expense_id  IS NULL)
    OR (kind = 'adjustment' AND deposit_id  IS NULL AND expense_id IS NULL AND transfer_id IS NULL)
  )
);
CREATE INDEX ledger_envelope_balance ON ledger_entries (envelope_id) INCLUDE (amount_minor);
CREATE INDEX ledger_envelope_spend   ON ledger_entries (envelope_id, occurred_on) INCLUDE (amount_minor)
  WHERE kind = 'expense';
CREATE INDEX ledger_account_activity ON ledger_entries (account_id, occurred_on DESC, id DESC);
CREATE INDEX ledger_deposit  ON ledger_entries (deposit_id)  WHERE deposit_id  IS NOT NULL;
CREATE INDEX ledger_expense  ON ledger_entries (expense_id)  WHERE expense_id  IS NOT NULL;
CREATE INDEX ledger_transfer ON ledger_entries (transfer_id) WHERE transfer_id IS NOT NULL;
CREATE UNIQUE INDEX ledger_expense_envelope_uq ON ledger_entries (expense_id, envelope_id)
  WHERE kind = 'expense';
CREATE TABLE envelope_limits (
  id           uuid PRIMARY KEY DEFAULT uuidv7(),
  envelope_id  uuid NOT NULL REFERENCES envelopes(id) ON DELETE CASCADE,
  period       limit_period NOT NULL,
  rolling_days int CHECK ((period = 'rolling_days') = (rolling_days IS NOT NULL AND rolling_days BETWEEN 1 AND 366)),
  amount_minor bigint NOT NULL CHECK (amount_minor > 0),
  created_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE NULLS NOT DISTINCT (envelope_id, period, rolling_days)
);

-- +goose Down
DROP TABLE envelope_limits;
DROP TABLE ledger_entries;
DROP TABLE transfers;
DROP TABLE expenses;
DROP TABLE recurring_expense_lines;
DROP TABLE recurring_expenses;
DROP TABLE deposits;
DROP TABLE split_preset_items;
DROP TABLE split_presets;
DROP TABLE envelopes;
DROP TABLE accounts;
DROP TABLE currencies;
DROP TABLE user_identities;
DROP TABLE sessions;
DROP TABLE users;
DROP TYPE recur_freq;
DROP TYPE limit_period;
DROP TYPE split_mode;
DROP TYPE entry_kind;
DROP TYPE account_kind;
DROP TYPE user_role;
