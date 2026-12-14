-- An absent row or an empty field inherits the corresponding site preference.
CREATE TABLE IF NOT EXISTS sources_user_appearance (
    user_id BIGINT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    color VARCHAR(32) NOT NULL DEFAULT '',
    mode VARCHAR(16) NOT NULL DEFAULT ''
);
