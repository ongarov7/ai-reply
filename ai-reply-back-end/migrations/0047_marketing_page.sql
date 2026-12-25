-- Marketing manages one public promotion. A fresh installation never publishes it.
CREATE TABLE marketing_page (
    id INTEGER PRIMARY KEY CHECK(id = 1),
    title TEXT NOT NULL, description TEXT NOT NULL, button_text TEXT NOT NULL,
    image_url TEXT NOT NULL, video_url TEXT NOT NULL,
    published INTEGER NOT NULL DEFAULT 0,
    revision INTEGER NOT NULL
);
CREATE TABLE marketing_media (
    path TEXT PRIMARY KEY, mime TEXT NOT NULL, content BLOB NOT NULL,
    created_at INTEGER NOT NULL, creator TEXT NOT NULL
);
CREATE TABLE giveaway_consents (
    number INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id TEXT NOT NULL UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    accepted_at INTEGER NOT NULL, version TEXT NOT NULL
);
-- Public results contain only the number shown on the broadcast.
-- Deleting an account removes its consent and breaks the user-number mapping.
CREATE TABLE giveaway_winners (
    stage INTEGER PRIMARY KEY CHECK(stage BETWEEN 1 AND 10),
    number INTEGER NOT NULL UNIQUE,
    recorded_at INTEGER NOT NULL
);
-- Optional permission for promotion pushes. Joining the draw never grants it.
CREATE TABLE giveaway_push_consents (
    user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    opted_in INTEGER NOT NULL CHECK(opted_in IN (0,1)),
    updated_at INTEGER NOT NULL
);
