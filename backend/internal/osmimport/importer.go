package osmimport

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/paulmach/osm"
	"github.com/paulmach/osm/osmpbf"
)

type Config struct {
	Path           string
	DecoderWorkers int
	NodeBatchSize  int
	WayBatchSize   int
	Force          bool
}

type Importer struct {
	db     *sql.DB
	config Config
}

type node struct {
	id       int64
	lon, lat float64
}

type coordinate struct {
	lon, lat float64
}

type road struct {
	osmID       int64
	name        string
	highwayType string
	lanes       int
	maxSpeed    int
	capacity    float64
	nodeIDs     []int64
}

var numberPattern = regexp.MustCompile(`\d+(?:[.,]\d+)?`)

func New(db *sql.DB, config Config) *Importer {
	if config.DecoderWorkers < 1 {
		config.DecoderWorkers = 1
	}
	if config.NodeBatchSize < 100 {
		config.NodeBatchSize = 100
	}
	if config.WayBatchSize < 10 {
		config.WayBatchSize = 10
	}
	return &Importer{db: db, config: config}
}

func (i *Importer) Run(ctx context.Context) error {
	info, err := os.Stat(i.config.Path)
	if err != nil {
		return fmt.Errorf("stat OSM extract: %w", err)
	}
	sourceKey := fmt.Sprintf("%s:%d:%d", filepath.Base(i.config.Path), info.Size(), info.ModTime().Unix())

	if err := i.prepare(ctx); err != nil {
		return err
	}
	if !i.config.Force {
		var exists bool
		if err := i.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM osm_import_runs WHERE source_key = $1 AND status = 'complete')`, sourceKey).Scan(&exists); err != nil {
			return err
		}
		if exists {
			slog.Info("OSM extract is already imported", "source", sourceKey)
			return nil
		}
	}

	if _, err := i.db.ExecContext(ctx, `INSERT INTO osm_import_runs (source_key, source_path, status, started_at)
		VALUES ($1, $2, 'running', NOW()) ON CONFLICT (source_key) DO UPDATE SET status = 'running', started_at = NOW(), finished_at = NULL, error = ''`, sourceKey, i.config.Path); err != nil {
		return err
	}

	slog.Info("OSM import started", "path", i.config.Path, "size_mb", info.Size()/1024/1024)
	if err := i.importNodes(ctx); err != nil {
		i.failRun(ctx, sourceKey, err)
		return err
	}
	roads, err := i.importWays(ctx)
	if err != nil {
		i.failRun(ctx, sourceKey, err)
		return err
	}
	if err := i.publish(ctx, sourceKey, roads); err != nil {
		i.failRun(ctx, sourceKey, err)
		return err
	}
	slog.Info("OSM import completed", "roads", roads)
	return nil
}

func (i *Importer) prepare(ctx context.Context) error {
	_, err := i.db.ExecContext(ctx, `
		CREATE UNLOGGED TABLE IF NOT EXISTS osm_import_nodes (
			id BIGINT PRIMARY KEY, lon DOUBLE PRECISION NOT NULL, lat DOUBLE PRECISION NOT NULL
		);
		CREATE UNLOGGED TABLE IF NOT EXISTS osm_import_roads (
			osm_id BIGINT PRIMARY KEY, name TEXT NOT NULL, highway_type TEXT NOT NULL,
			lanes INTEGER NOT NULL, max_speed INTEGER NOT NULL, capacity DOUBLE PRECISION NOT NULL,
			geom geometry(LineString, 4326) NOT NULL
		);
		TRUNCATE osm_import_nodes, osm_import_roads;`)
	return err
}

func (i *Importer) importNodes(ctx context.Context) error {
	file, err := os.Open(i.config.Path)
	if err != nil {
		return err
	}
	defer file.Close()

	scanner := osmpbf.New(ctx, file, i.config.DecoderWorkers)
	scanner.SkipWays = true
	scanner.SkipRelations = true
	defer scanner.Close()

	batch := make([]node, 0, i.config.NodeBatchSize)
	var count int64
	started := time.Now()
	for scanner.Scan() {
		value, ok := scanner.Object().(*osm.Node)
		if !ok {
			continue
		}
		batch = append(batch, node{id: int64(value.ID), lon: value.Lon, lat: value.Lat})
		if len(batch) >= i.config.NodeBatchSize {
			if err := i.insertNodes(ctx, batch); err != nil {
				return err
			}
			count += int64(len(batch))
			batch = batch[:0]
			if count%1_000_000 == 0 {
				slog.Info("OSM nodes imported", "count", count, "elapsed", time.Since(started).Round(time.Second))
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("scan OSM nodes: %w", err)
	}
	if len(batch) > 0 {
		if err := i.insertNodes(ctx, batch); err != nil {
			return err
		}
		count += int64(len(batch))
	}
	slog.Info("OSM node pass completed", "nodes", count, "elapsed", time.Since(started).Round(time.Second))
	return nil
}

func (i *Importer) insertNodes(ctx context.Context, nodes []node) error {
	var query strings.Builder
	query.WriteString(`INSERT INTO osm_import_nodes (id, lon, lat) VALUES `)
	args := make([]any, 0, len(nodes)*3)
	for index, value := range nodes {
		if index > 0 {
			query.WriteByte(',')
		}
		base := index * 3
		fmt.Fprintf(&query, "($%d,$%d,$%d)", base+1, base+2, base+3)
		args = append(args, value.id, value.lon, value.lat)
	}
	query.WriteString(` ON CONFLICT (id) DO UPDATE SET lon = EXCLUDED.lon, lat = EXCLUDED.lat`)
	_, err := i.db.ExecContext(ctx, query.String(), args...)
	return err
}

func (i *Importer) importWays(ctx context.Context) (int64, error) {
	file, err := os.Open(i.config.Path)
	if err != nil {
		return 0, err
	}
	defer file.Close()

	scanner := osmpbf.New(ctx, file, i.config.DecoderWorkers)
	scanner.SkipNodes = true
	scanner.SkipRelations = true
	scanner.FilterWay = func(value *osm.Way) bool { return value.Tags.Find("highway") != "" && value.Tags.Find("area") != "yes" }
	defer scanner.Close()

	batch := make([]road, 0, i.config.WayBatchSize)
	var count int64
	started := time.Now()
	for scanner.Scan() {
		value, ok := scanner.Object().(*osm.Way)
		if !ok || len(value.Nodes) < 2 {
			continue
		}
		batch = append(batch, roadFromWay(value))
		if len(batch) >= i.config.WayBatchSize {
			inserted, err := i.insertRoads(ctx, batch)
			if err != nil {
				return count, err
			}
			count += int64(inserted)
			batch = batch[:0]
			if count > 0 && count%100_000 < int64(inserted) {
				slog.Info("OSM roads imported", "count", count, "elapsed", time.Since(started).Round(time.Second))
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return count, fmt.Errorf("scan OSM ways: %w", err)
	}
	if len(batch) > 0 {
		inserted, err := i.insertRoads(ctx, batch)
		if err != nil {
			return count, err
		}
		count += int64(inserted)
	}
	slog.Info("OSM way pass completed", "roads", count, "elapsed", time.Since(started).Round(time.Second))
	return count, nil
}

func (i *Importer) insertRoads(ctx context.Context, roads []road) (int, error) {
	uniqueIDs := make(map[int64]struct{})
	for _, value := range roads {
		for _, id := range value.nodeIDs {
			uniqueIDs[id] = struct{}{}
		}
	}
	ids := make([]int64, 0, len(uniqueIDs))
	for id := range uniqueIDs {
		ids = append(ids, id)
	}
	coordinates, err := i.loadCoordinates(ctx, ids)
	if err != nil {
		return 0, err
	}

	type insertRoad struct {
		road
		wkt string
	}
	valid := make([]insertRoad, 0, len(roads))
	for _, value := range roads {
		points := make([]coordinate, 0, len(value.nodeIDs))
		for _, id := range value.nodeIDs {
			point, ok := coordinates[id]
			if !ok {
				continue
			}
			if len(points) == 0 || point != points[len(points)-1] {
				points = append(points, point)
			}
		}
		if len(points) < 2 {
			continue
		}
		valid = append(valid, insertRoad{road: value, wkt: lineString(points)})
	}
	if len(valid) == 0 {
		return 0, nil
	}

	var query strings.Builder
	query.WriteString(`INSERT INTO osm_import_roads (osm_id, name, highway_type, lanes, max_speed, capacity, geom) VALUES `)
	args := make([]any, 0, len(valid)*7)
	for index, value := range valid {
		if index > 0 {
			query.WriteByte(',')
		}
		base := index * 7
		fmt.Fprintf(&query, "($%d,$%d,$%d,$%d,$%d,$%d,ST_GeomFromText($%d,4326))", base+1, base+2, base+3, base+4, base+5, base+6, base+7)
		args = append(args, value.osmID, value.name, value.highwayType, value.lanes, value.maxSpeed, value.capacity, value.wkt)
	}
	query.WriteString(` ON CONFLICT (osm_id) DO UPDATE SET name=EXCLUDED.name, highway_type=EXCLUDED.highway_type,
		lanes=EXCLUDED.lanes, max_speed=EXCLUDED.max_speed, capacity=EXCLUDED.capacity, geom=EXCLUDED.geom`)
	_, err = i.db.ExecContext(ctx, query.String(), args...)
	return len(valid), err
}

func (i *Importer) loadCoordinates(ctx context.Context, ids []int64) (map[int64]coordinate, error) {
	result := make(map[int64]coordinate, len(ids))
	const coordinateQueryBatchSize = 20_000
	for start := 0; start < len(ids); start += coordinateQueryBatchSize {
		end := min(start+coordinateQueryBatchSize, len(ids))
		if err := i.loadCoordinateBatch(ctx, ids[start:end], result); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (i *Importer) loadCoordinateBatch(ctx context.Context, ids []int64, result map[int64]coordinate) error {
	if len(ids) == 0 {
		return nil
	}
	var query strings.Builder
	query.WriteString(`SELECT id, lon, lat FROM osm_import_nodes WHERE id IN (`)
	args := make([]any, len(ids))
	for index, id := range ids {
		if index > 0 {
			query.WriteByte(',')
		}
		fmt.Fprintf(&query, "$%d", index+1)
		args[index] = id
	}
	query.WriteByte(')')
	rows, err := i.db.QueryContext(ctx, query.String(), args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var value coordinate
		if err := rows.Scan(&id, &value.lon, &value.lat); err != nil {
			return err
		}
		result[id] = value
	}
	return rows.Err()
}

func (i *Importer) publish(ctx context.Context, sourceKey string, roadCount int64) error {
	tx, err := i.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Update OSM metadata while preserving dispatcher-defined current_load and
	// stable database IDs for segments that still exist in the new extract.
	if _, err := tx.ExecContext(ctx, `
		UPDATE road_segments AS target
		SET name = source.name,
			highway_type = source.highway_type,
			lanes = source.lanes,
			max_speed = source.max_speed,
			capacity = source.capacity,
			geom = source.geom,
			updated_at = NOW()
		FROM osm_import_roads AS source
		WHERE target.osm_id = source.osm_id`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO road_segments (osm_id, name, highway_type, lanes, max_speed, capacity, current_load, geom)
		SELECT source.osm_id, source.name, source.highway_type, source.lanes, source.max_speed,
			source.capacity, source.capacity * 0.35, source.geom
		FROM osm_import_roads AS source
		WHERE NOT EXISTS (SELECT 1 FROM road_segments AS target WHERE target.osm_id = source.osm_id)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM road_segments AS target
		WHERE target.osm_id > 0
			AND NOT EXISTS (SELECT 1 FROM osm_import_roads AS source WHERE source.osm_id = target.osm_id)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE osm_import_runs SET status='complete', road_count=$2, finished_at=NOW(), error='' WHERE source_key=$1`, sourceKey, roadCount); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	_, _ = i.db.ExecContext(ctx, `TRUNCATE osm_import_nodes, osm_import_roads`)
	return nil
}

func (i *Importer) failRun(ctx context.Context, sourceKey string, importErr error) {
	_, _ = i.db.ExecContext(ctx, `UPDATE osm_import_runs SET status='failed', finished_at=NOW(), error=$2 WHERE source_key=$1`, sourceKey, importErr.Error())
}

func roadFromWay(value *osm.Way) road {
	highwayType := value.Tags.Find("highway")
	lanes := parsePositiveInt(value.Tags.Find("lanes"), defaultLanes(highwayType))
	maxSpeed := parseSpeed(value.Tags.Find("maxspeed"), defaultSpeed(highwayType))
	nodeIDs := make([]int64, len(value.Nodes))
	for index, wayNode := range value.Nodes {
		nodeIDs[index] = int64(wayNode.ID)
	}
	return road{
		osmID: int64(value.ID), name: value.Tags.Find("name"), highwayType: highwayType,
		lanes: lanes, maxSpeed: maxSpeed, capacity: float64(lanes) * capacityPerLane(highwayType), nodeIDs: nodeIDs,
	}
}

func parsePositiveInt(value string, fallback int) int {
	match := numberPattern.FindString(value)
	if match == "" {
		return fallback
	}
	parsed, err := strconv.ParseFloat(strings.ReplaceAll(match, ",", "."), 64)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return int(math.Round(parsed))
}

func parseSpeed(value string, fallback int) int {
	speed := parsePositiveInt(value, fallback)
	if strings.Contains(strings.ToLower(value), "mph") {
		speed = int(math.Round(float64(speed) * 1.60934))
	}
	return speed
}

func defaultLanes(highway string) int {
	switch highway {
	case "motorway", "trunk":
		return 2
	default:
		return 1
	}
}

func defaultSpeed(highway string) int {
	switch highway {
	case "motorway":
		return 110
	case "trunk":
		return 90
	case "primary":
		return 70
	case "secondary":
		return 60
	case "tertiary":
		return 50
	case "residential", "living_street":
		return 30
	default:
		return 40
	}
}

func capacityPerLane(highway string) float64 {
	switch highway {
	case "motorway":
		return 2200
	case "trunk":
		return 2000
	case "primary":
		return 1800
	case "secondary":
		return 1500
	case "tertiary":
		return 1200
	case "residential", "living_street":
		return 800
	case "service":
		return 500
	default:
		return 700
	}
}

func lineString(points []coordinate) string {
	var builder strings.Builder
	builder.WriteString("LINESTRING(")
	for index, point := range points {
		if index > 0 {
			builder.WriteByte(',')
		}
		builder.WriteString(strconv.FormatFloat(point.lon, 'f', 7, 64))
		builder.WriteByte(' ')
		builder.WriteString(strconv.FormatFloat(point.lat, 'f', 7, 64))
	}
	builder.WriteByte(')')
	return builder.String()
}
