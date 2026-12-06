package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

type Store struct {
	db *bun.DB
}

type Marker struct {
	bun.BaseModel `bun:"table:custom_markers,alias:m"`
	ID            int64   `bun:"id,pk,autoincrement"`
	Title         string  `bun:"title,notnull"`
	MarkerType    string  `bun:"marker_type,notnull"`
	Description   string  `bun:"description,notnull"`
	Longitude     float64 `bun:"longitude,scanonly"`
	Latitude      float64 `bun:"latitude,scanonly"`
}

type RoadSegment struct {
	bun.BaseModel `bun:"table:road_segments,alias:r"`
	ID            int64   `bun:"id,pk,autoincrement"`
	Name          string  `bun:"name"`
	HighwayType   string  `bun:"highway_type"`
	Lanes         int     `bun:"lanes"`
	MaxSpeed      int     `bun:"max_speed"`
	Capacity      float64 `bun:"capacity"`
	CurrentLoad   float64 `bun:"current_load"`
	LoadFactor    float64 `bun:"load_factor,scanonly"`
}

func New(db *sql.DB) *Store {
	return &Store{db: bun.NewDB(db, pgdialect.New())}
}

func (s *Store) ApplyMigrations(ctx context.Context, path string) error {
	query, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read migration %q: %w", path, err)
	}
	if _, err := s.db.ExecContext(ctx, string(query)); err != nil {
		return fmt.Errorf("execute migration: %w", err)
	}
	return nil
}

func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

func (s *Store) VectorTile(ctx context.Context, z, x, y int) ([]byte, error) {
	const query = `
		WITH bounds AS (
			SELECT
				ST_TileEnvelope(?, ?, ?) AS geom_3857,
				ST_Transform(ST_TileEnvelope(?, ?, ?), 4326) AS geom_4326
		), tile_data AS (
			SELECT r.id, COALESCE(r.osm_id, 0) AS osm_id, COALESCE(r.name, '') AS name,
				r.highway_type, r.lanes, r.max_speed, r.capacity, r.current_load,
				ROUND((r.current_load / NULLIF(r.capacity, 0))::numeric, 3)::float8 AS load_factor,
				ST_AsMVTGeom(ST_Transform(r.geom, 3857), bounds.geom_3857, 4096, 64, true) AS geom
			FROM road_segments r, bounds
			WHERE r.geom && bounds.geom_4326
				AND ST_Intersects(r.geom, bounds.geom_4326)
				AND (
					? >= 13
					OR (? >= 10 AND r.highway_type IN ('motorway', 'motorway_link', 'trunk', 'trunk_link', 'primary', 'primary_link', 'secondary'))
					OR (? < 10 AND r.highway_type IN ('motorway', 'motorway_link', 'trunk', 'trunk_link', 'primary'))
				)
		)
		SELECT COALESCE(ST_AsMVT(tile_data, 'roads', 4096, 'geom'), ''::bytea) FROM tile_data`
	var tile []byte
	if err := s.db.NewRaw(query, z, x, y, z, x, y, z, z, z).Scan(ctx, &tile); err != nil {
		return nil, err
	}
	return tile, nil
}

func (s *Store) Markers(ctx context.Context) ([]Marker, error) {
	markers := make([]Marker, 0)
	err := s.db.NewSelect().
		Model(&markers).
		Column("id", "title", "marker_type", "description").
		ColumnExpr("ST_X(geom) AS longitude").
		ColumnExpr("ST_Y(geom) AS latitude").
		OrderExpr("id ASC").
		Scan(ctx)
	return markers, err
}

func (s *Store) CreateMarker(ctx context.Context, marker Marker) (Marker, error) {
	const query = `INSERT INTO custom_markers (title, marker_type, description, geom)
		VALUES (?, ?, ?, ST_SetSRID(ST_Point(?, ?), 4326)) RETURNING id`
	err := s.db.NewRaw(query, marker.Title, marker.MarkerType, marker.Description, marker.Longitude, marker.Latitude).Scan(ctx, &marker.ID)
	return marker, err
}

func (s *Store) DeleteMarker(ctx context.Context, id int64) (bool, error) {
	result, err := s.db.NewDelete().Table("custom_markers").Where("id = ?", id).Exec(ctx)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count > 0, err
}

func (s *Store) RoadSegment(ctx context.Context, id int64) (RoadSegment, error) {
	var road RoadSegment
	err := s.db.NewSelect().
		Model(&road).
		Column("id", "name", "highway_type", "lanes", "max_speed", "capacity", "current_load").
		ColumnExpr("ROUND((current_load / NULLIF(capacity, 0))::numeric, 3)::float8 AS load_factor").
		Where("id = ?", id).
		Limit(1).
		Scan(ctx)
	return road, err
}

func (s *Store) UpdateRoadLoad(ctx context.Context, id int64, currentLoad float64) (RoadSegment, error) {
	result, err := s.db.NewUpdate().
		Table("road_segments").
		Set("current_load = ?", currentLoad).
		Set("updated_at = NOW()").
		Where("id = ?", id).
		Exec(ctx)
	if err != nil {
		return RoadSegment{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return RoadSegment{}, err
	}
	if count == 0 {
		return RoadSegment{}, sql.ErrNoRows
	}
	return s.RoadSegment(ctx, id)
}
