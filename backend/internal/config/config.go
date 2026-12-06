package config

import "time"

type Config struct {
	Address             string        `env:"APP_ADDR, default=:8080"`
	DatabaseURL         string        `env:"DATABASE_URL, default=postgres://optiroute:optiroute@db:5432/optiroute?sslmode=disable"`
	DatabaseReadTimeout time.Duration `env:"DATABASE_READ_TIMEOUT, default=30s"`
	ValhallaURL         string        `env:"VALHALLA_URL, default=http://valhalla:8002"`
	MigrationsPath      string        `env:"MIGRATIONS_PATH, default=./migrations/000001_init.up.sql"`
	RequestTimeout      time.Duration `env:"REQUEST_TIMEOUT, default=60s"`
}

type ImporterConfig struct {
	DatabaseURL         string        `env:"DATABASE_URL, default=postgres://optiroute:optiroute@db:5432/optiroute?sslmode=disable"`
	DatabaseReadTimeout time.Duration `env:"DATABASE_READ_TIMEOUT, default=30m"`
	MigrationsPath      string        `env:"MIGRATIONS_PATH, default=./migrations/000001_init.up.sql"`
	OSMPath             string        `env:"OSM_PATH, default=/data/osm/central-fed-district-latest.osm.pbf"`
	OSMURL              string        `env:"OSM_URL, default=https://download.geofabrik.de/russia/central-fed-district-latest.osm.pbf"`
	DecoderWorkers      int           `env:"IMPORT_DECODER_WORKERS, default=2"`
	NodeBatchSize       int           `env:"IMPORT_NODE_BATCH_SIZE, default=5000"`
	WayBatchSize        int           `env:"IMPORT_WAY_BATCH_SIZE, default=1000"`
	Force               bool          `env:"IMPORT_FORCE, default=false"`
}
