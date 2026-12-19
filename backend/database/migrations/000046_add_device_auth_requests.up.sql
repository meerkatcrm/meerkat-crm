-- Pending sign-ins of native apps (device authorization, modelled on RFC 8628). A row lives
-- for a few minutes: an app creates it, a signed-in user approves or denies it by user_code,
-- and the app's poll with the device code trades an approved row for an API token.
-- Only the hash of the device code is stored, like api_tokens.token_hash.
CREATE TABLE device_auth_requests (
    id               INTEGER  PRIMARY KEY AUTOINCREMENT,
    created_at       DATETIME NOT NULL,
    expires_at       DATETIME NOT NULL,
    device_code_hash TEXT     NOT NULL UNIQUE,
    user_code        TEXT     NOT NULL UNIQUE,
    name             TEXT     NOT NULL,
    status           TEXT     NOT NULL DEFAULT 'pending',
    user_id          INTEGER, -- who approved; NULL until then
    last_polled_at   DATETIME,
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
);
