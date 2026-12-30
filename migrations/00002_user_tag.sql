-- +goose Up
-- 同じ表示名の別人を見分けるための固有ID
ALTER TABLE users ADD COLUMN tag text;
-- これまで表示名を変える手段は無かったので、既存の名前はすべて仮の名前
UPDATE users SET
    tag = substr(replace(gen_random_uuid()::text, '-', ''), 1, 6),
    display_name = 'ユーザー';
ALTER TABLE users
    ALTER COLUMN tag SET NOT NULL,
    ADD CONSTRAINT users_tag_key UNIQUE (tag);

-- +goose Down
ALTER TABLE users DROP COLUMN tag;
