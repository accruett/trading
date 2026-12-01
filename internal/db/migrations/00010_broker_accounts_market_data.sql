-- +goose Up
-- The account marketd streams live ticks from. App-wide, not per user;
-- replaces MARKETD_TICKER_USER_ID.
ALTER TABLE broker_accounts ADD COLUMN market_data boolean NOT NULL DEFAULT false;
-- At most one market-data account in the whole app.
CREATE UNIQUE INDEX broker_accounts_market_data_idx ON broker_accounts (market_data) WHERE market_data;
-- Existing installs: the oldest Zerodha account, as a new account would be.
UPDATE broker_accounts SET market_data = true
WHERE id = (SELECT min(id) FROM broker_accounts WHERE broker = 'zerodha');

-- +goose Down
ALTER TABLE broker_accounts DROP COLUMN market_data;
