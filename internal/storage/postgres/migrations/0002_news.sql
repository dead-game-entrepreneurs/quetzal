-- News and messages of the day that games show, edited through the admin API
-- (docs/admin-api.md). Each title's module validates its items and decides
-- what an id means: a locale key for a message of the day, its own id for posts.
CREATE TABLE news_items (
    game       text NOT NULL,                 -- tenant key, such as 25tolife
    id         text NOT NULL,
    locale     text NOT NULL DEFAULT '',      -- '' serves every language
    published  date,                          -- only for titles that show a date
    body       text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by text,                          -- the admin's hub account; NULL if unknown
    PRIMARY KEY (game, id)
);
