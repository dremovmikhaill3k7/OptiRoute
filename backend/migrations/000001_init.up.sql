CREATE EXTENSION IF NOT EXISTS postgis;

-- Keep extension SQL objects compatible when the container receives a newer
-- PostGIS package while the persistent PostgreSQL volume is retained.
DO $upgrade$
BEGIN
    ALTER EXTENSION postgis UPDATE;
    IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'postgis_topology') THEN
        ALTER EXTENSION postgis_topology UPDATE;
    END IF;
END
$upgrade$;

SELECT postgis_extensions_upgrade();

CREATE TABLE IF NOT EXISTS road_segments (
    id BIGSERIAL PRIMARY KEY,
    osm_id BIGINT UNIQUE,
    name TEXT NOT NULL DEFAULT '',
    highway_type TEXT NOT NULL,
    lanes INTEGER NOT NULL DEFAULT 1 CHECK (lanes > 0),
    max_speed INTEGER NOT NULL DEFAULT 60 CHECK (max_speed > 0),
    capacity DOUBLE PRECISION NOT NULL CHECK (capacity > 0),
    current_load DOUBLE PRECISION NOT NULL DEFAULT 0 CHECK (current_load >= 0),
    geom geometry(LineString, 4326) NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS road_segments_geom_gist ON road_segments USING GIST (geom);

CREATE TABLE IF NOT EXISTS custom_markers (
    id BIGSERIAL PRIMARY KEY,
    title TEXT NOT NULL,
    marker_type TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    geom geometry(Point, 4326) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS custom_markers_geom_gist ON custom_markers USING GIST (geom);

CREATE TABLE IF NOT EXISTS osm_import_runs (
    source_key TEXT PRIMARY KEY,
    source_path TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('running', 'complete', 'failed')),
    road_count BIGINT NOT NULL DEFAULT 0,
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ,
    error TEXT NOT NULL DEFAULT ''
);

-- A compact Moscow demo graph keeps the interface useful before an OSM import.
INSERT INTO road_segments (osm_id, name, highway_type, lanes, max_speed, capacity, current_load, geom) VALUES
    (-1001, 'Садовое кольцо', 'primary', 4, 60, 7200, 5040, ST_GeomFromText('LINESTRING(37.6030 55.7690, 37.6200 55.7730, 37.6380 55.7670)', 4326)),
    (-1002, 'Садовое кольцо', 'primary', 4, 60, 7200, 6190, ST_GeomFromText('LINESTRING(37.6380 55.7670, 37.6470 55.7530, 37.6400 55.7380)', 4326)),
    (-1003, 'Садовое кольцо', 'primary', 4, 60, 7200, 3460, ST_GeomFromText('LINESTRING(37.6400 55.7380, 37.6200 55.7280, 37.5990 55.7330)', 4326)),
    (-1004, 'Садовое кольцо', 'primary', 4, 60, 7200, 5760, ST_GeomFromText('LINESTRING(37.5990 55.7330, 37.5840 55.7470, 37.5880 55.7620, 37.6030 55.7690)', 4326)),
    (-1005, 'Тверская улица', 'secondary', 3, 50, 4800, 4180, ST_GeomFromText('LINESTRING(37.6176 55.7522, 37.6090 55.7612, 37.6030 55.7690, 37.5960 55.7770)', 4326)),
    (-1006, 'Большая Никитская', 'secondary', 2, 50, 3200, 1240, ST_GeomFromText('LINESTRING(37.6030 55.7690, 37.6050 55.7590, 37.6176 55.7522)', 4326)),
    (-1007, 'Моховая улица', 'secondary', 3, 50, 4800, 3310, ST_GeomFromText('LINESTRING(37.5980 55.7520, 37.6176 55.7522, 37.6290 55.7560)', 4326)),
    (-1008, 'Пречистенская набережная', 'primary', 3, 60, 5400, 4590, ST_GeomFromText('LINESTRING(37.5840 55.7470, 37.5980 55.7410, 37.6150 55.7370, 37.6400 55.7380)', 4326)),
    (-1009, 'Чистопрудный бульвар', 'secondary', 2, 40, 3000, 2790, ST_GeomFromText('LINESTRING(37.6380 55.7670, 37.6450 55.7610, 37.6470 55.7530)', 4326)),
    (-1010, 'Петровка', 'tertiary', 2, 40, 2800, 980, ST_GeomFromText('LINESTRING(37.6200 55.7730, 37.6176 55.7522)', 4326)),
    (-1011, 'Остоженка', 'tertiary', 2, 40, 2800, 1930, ST_GeomFromText('LINESTRING(37.5840 55.7470, 37.5980 55.7520, 37.6176 55.7522)', 4326)),
    (-1012, 'Яузская улица', 'tertiary', 2, 40, 2800, 1430, ST_GeomFromText('LINESTRING(37.6470 55.7530, 37.6550 55.7460, 37.6400 55.7380)', 4326))
ON CONFLICT (osm_id) DO NOTHING;

INSERT INTO custom_markers (title, marker_type, description, geom)
SELECT 'Центральный склад', 'warehouse', 'Демонстрационная метка', ST_SetSRID(ST_Point(37.5945, 55.7597), 4326)
WHERE NOT EXISTS (SELECT 1 FROM custom_markers WHERE title = 'Центральный склад');

INSERT INTO custom_markers (title, marker_type, description, geom)
SELECT 'Пункт доставки', 'delivery', 'Демонстрационная метка', ST_SetSRID(ST_Point(37.6390, 55.7460), 4326)
WHERE NOT EXISTS (SELECT 1 FROM custom_markers WHERE title = 'Пункт доставки');
