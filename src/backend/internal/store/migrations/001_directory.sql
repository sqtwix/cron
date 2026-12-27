CREATE TABLE stops (
    stop_id text PRIMARY KEY,
    name text NOT NULL,
    search_name text NOT NULL,
    lat double precision NOT NULL CHECK (lat BETWEEN -90 AND 90),
    lon double precision NOT NULL CHECK (lon BETWEEN -180 AND 180)
);
CREATE INDEX stops_search_idx ON stops(search_name text_pattern_ops);
CREATE TABLE routes (
    route_id text PRIMARY KEY,
    short_name text NOT NULL,
    long_name text NOT NULL,
    search_short text NOT NULL,
    search_long text NOT NULL,
    route_type integer NOT NULL CHECK (route_type >= 0),
    CHECK (short_name <> '' OR long_name <> '')
);
CREATE INDEX routes_short_idx ON routes(search_short text_pattern_ops);
CREATE INDEX routes_long_idx ON routes(search_long text_pattern_ops);
CREATE TABLE route_stops (
    stop_id text REFERENCES stops NOT NULL,
    route_id text REFERENCES routes NOT NULL,
    active boolean NOT NULL,
    PRIMARY KEY (stop_id, route_id)
);
CREATE INDEX route_stops_route_idx ON route_stops(route_id, stop_id);
CREATE TABLE feed_state (
    source text PRIMARY KEY,
    last_success_at timestamptz NOT NULL
);
