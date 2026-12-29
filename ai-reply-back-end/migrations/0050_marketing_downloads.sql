-- Daily counts only. Report dates are the original store calendar labels.
-- Previous servers can keep running with the new table and index in place.
CREATE TABLE store_downloads (
    platform   TEXT NOT NULL CHECK (platform IN ('ios', 'android')),
    app_id     TEXT NOT NULL,
    report_day TEXT NOT NULL,
    quantity   INTEGER NOT NULL CHECK (quantity >= 0),
    PRIMARY KEY (platform, app_id, report_day)
) WITHOUT ROWID;

CREATE INDEX idx_installations_first_seen_platform ON app_installations (first_seen_at, platform);
