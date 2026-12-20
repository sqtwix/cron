CREATE TABLE users (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    token_hash bytea NOT NULL UNIQUE CHECK (octet_length(token_hash) = 32),
    fcm_token text UNIQUE CHECK (fcm_token <> ''),
    telegram_chat_id bigint UNIQUE CHECK (telegram_chat_id <> 0),
    CHECK (fcm_token IS NOT NULL OR telegram_chat_id IS NOT NULL)
);
CREATE TABLE patterns (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES users ON DELETE CASCADE,
    stop_id text NOT NULL REFERENCES stops,
    name text NOT NULL CHECK (length(name) BETWEEN 1 AND 80 AND name = btrim(name)),
    active boolean NOT NULL DEFAULT false,
    days_of_week smallint NOT NULL CHECK (days_of_week BETWEEN 1 AND 127),
    notify_before_min smallint NOT NULL DEFAULT 5 CHECK (notify_before_min BETWEEN 1 AND 60),
    UNIQUE (id, stop_id)
);
CREATE INDEX patterns_owner_idx ON patterns(user_id, id);
CREATE TABLE pattern_routes (
    pattern_id bigint NOT NULL,
    route_id text NOT NULL,
    stop_id text NOT NULL,
    PRIMARY KEY (pattern_id, route_id),
    FOREIGN KEY (pattern_id, stop_id) REFERENCES patterns(id, stop_id) ON DELETE CASCADE,
    FOREIGN KEY (stop_id, route_id) REFERENCES route_stops(stop_id, route_id)
);
CREATE TABLE pattern_intervals (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    pattern_id bigint NOT NULL REFERENCES patterns ON DELETE CASCADE,
    window_start time NOT NULL,
    window_end time NOT NULL,
    last_notified_at timestamptz,
    CHECK (window_start < window_end AND window_end < time '24:00'),
    CHECK (extract(second FROM window_start) = 0 AND extract(second FROM window_end) = 0),
    UNIQUE (pattern_id, window_start, window_end)
);
CREATE INDEX pattern_intervals_window_idx ON pattern_intervals(window_end, window_start);
