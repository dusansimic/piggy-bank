-- Deleting a user must remove all of the user's data in one statement.
-- RESTRICT is checked at once, so it fails inside a cascade; NO ACTION is checked at the
-- end of the statement, after the cascade has removed the referencing rows. Deleting a
-- single envelope that still has entries or recurring lines stays blocked.

-- +goose Up
ALTER TABLE ledger_entries
  ADD CONSTRAINT ledger_entries_account_id_fkey
  FOREIGN KEY (account_id) REFERENCES accounts(id) ON DELETE CASCADE;

ALTER TABLE recurring_expense_lines
  DROP CONSTRAINT recurring_expense_lines_envelope_id_fkey,
  ADD CONSTRAINT recurring_expense_lines_envelope_id_fkey
  FOREIGN KEY (envelope_id) REFERENCES envelopes(id);

-- +goose Down
ALTER TABLE recurring_expense_lines
  DROP CONSTRAINT recurring_expense_lines_envelope_id_fkey,
  ADD CONSTRAINT recurring_expense_lines_envelope_id_fkey
  FOREIGN KEY (envelope_id) REFERENCES envelopes(id) ON DELETE RESTRICT;

ALTER TABLE ledger_entries DROP CONSTRAINT ledger_entries_account_id_fkey;
