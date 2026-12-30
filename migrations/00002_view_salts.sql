-- +goose Up
-- 再生の重複判定に使う日替わりの salt。過去の日の行は次の記録のときに消す
CREATE TABLE view_salts (
    day  date PRIMARY KEY,
    salt bytea NOT NULL
);

-- +goose Down
DROP TABLE view_salts;
