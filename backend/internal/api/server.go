package api

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"

	"optiroute/internal/openapi"
	"optiroute/internal/store"
)

type Server struct {
	store    *store.Store
	valhalla *ValhallaClient
}

var _ openapi.ServerInterface = (*Server)(nil)

func New(repository *store.Store, valhallaURL string, timeout time.Duration) http.Handler {
	server := &Server{
		store: repository,
		valhalla: &ValhallaClient{
			baseURL: strings.TrimRight(valhallaURL, "/"),
			client:  &http.Client{Timeout: timeout},
		},
	}

	e := echo.New()
	e.HideBanner = true
	e.HidePort = true
	e.Use(middleware.Recover())
	e.Use(middleware.BodyLimit("1M"))
	e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins: []string{"*"},
		AllowMethods: []string{http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodDelete, http.MethodOptions},
		AllowHeaders: []string{echo.HeaderContentType},
	}))
	e.Use(requestLogger)
	e.HTTPErrorHandler = httpErrorHandler

	openapi.RegisterHandlers(e, server)
	e.GET("/api/openapi.json", func(ctx echo.Context) error {
		spec, err := openapi.GetSpecJSON()
		if err != nil {
			return err
		}
		return ctx.Blob(http.StatusOK, echo.MIMEApplicationJSON, spec)
	})
	return e
}

func (s *Server) GetHealth(ctx echo.Context) error {
	databaseStatus := openapi.HealthDatabaseOk
	if err := s.store.Ping(ctx.Request().Context()); err != nil {
		databaseStatus = openapi.HealthDatabaseUnavailable
	}
	valhallaStatus := openapi.HealthValhallaOk
	if err := s.valhalla.Ping(ctx.Request().Context()); err != nil {
		valhallaStatus = openapi.HealthValhallaUnavailable
	}
	if databaseStatus != openapi.HealthDatabaseOk {
		return writeError(ctx, http.StatusServiceUnavailable, "database is unavailable")
	}
	status := openapi.HealthStatusOk
	if valhallaStatus != openapi.HealthValhallaOk {
		status = openapi.HealthStatusDegraded
	}
	return ctx.JSON(http.StatusOK, openapi.Health{
		Status: status, Database: databaseStatus, Valhalla: valhallaStatus,
	})
}

func (s *Server) GetVectorTile(ctx echo.Context, z openapi.TileZ, x openapi.TileX, tileName openapi.TileName) error {
	if !strings.HasSuffix(tileName, ".pbf") {
		return writeError(ctx, http.StatusBadRequest, "invalid tile name")
	}
	y, err := strconv.Atoi(strings.TrimSuffix(tileName, ".pbf"))
	if err != nil || z < 0 || z > 22 || x < 0 || y < 0 || x >= 1<<z || y >= 1<<z {
		return writeError(ctx, http.StatusBadRequest, "invalid tile coordinates")
	}
	tile, err := s.store.VectorTile(ctx.Request().Context(), z, x, y)
	if err != nil {
		return fmt.Errorf("build vector tile: %w", err)
	}
	ctx.Response().Header().Set(echo.HeaderCacheControl, "public, max-age=30")
	return ctx.Blob(http.StatusOK, "application/vnd.mapbox-vector-tile", tile)
}

func (s *Server) ListMarkers(ctx echo.Context) error {
	markers, err := s.store.Markers(ctx.Request().Context())
	if err != nil {
		return fmt.Errorf("load markers: %w", err)
	}
	response := make([]openapi.Marker, 0, len(markers))
	for _, marker := range markers {
		response = append(response, markerResponse(marker))
	}
	return ctx.JSON(http.StatusOK, response)
}

func (s *Server) CreateMarker(ctx echo.Context) error {
	var input openapi.MarkerInput
	if err := ctx.Bind(&input); err != nil {
		return writeError(ctx, http.StatusBadRequest, "invalid JSON body")
	}
	input.Title = strings.TrimSpace(input.Title)
	input.MarkerType = strings.TrimSpace(input.MarkerType)
	if input.Title == "" || input.MarkerType == "" {
		return writeError(ctx, http.StatusUnprocessableEntity, "title and markerType are required")
	}
	if utf8.RuneCountInString(input.Title) > 100 || utf8.RuneCountInString(input.MarkerType) > 50 {
		return writeError(ctx, http.StatusUnprocessableEntity, "marker fields are too long")
	}
	if !validCoordinates(input.Longitude, input.Latitude) {
		return writeError(ctx, http.StatusUnprocessableEntity, "invalid marker coordinates")
	}
	description := ""
	if input.Description != nil {
		description = strings.TrimSpace(*input.Description)
	}
	if utf8.RuneCountInString(description) > 500 {
		return writeError(ctx, http.StatusUnprocessableEntity, "description is too long")
	}
	created, err := s.store.CreateMarker(ctx.Request().Context(), store.Marker{
		Title: input.Title, MarkerType: input.MarkerType, Description: description,
		Longitude: input.Longitude, Latitude: input.Latitude,
	})
	if err != nil {
		return fmt.Errorf("create marker: %w", err)
	}
	return ctx.JSON(http.StatusCreated, markerResponse(created))
}

func (s *Server) DeleteMarker(ctx echo.Context, id openapi.EntityID) error {
	deleted, err := s.store.DeleteMarker(ctx.Request().Context(), id)
	if err != nil {
		return fmt.Errorf("delete marker: %w", err)
	}
	if !deleted {
		return writeError(ctx, http.StatusNotFound, "marker not found")
	}
	return ctx.NoContent(http.StatusNoContent)
}

func (s *Server) GetRoadSegment(ctx echo.Context, id openapi.EntityID) error {
	road, err := s.store.RoadSegment(ctx.Request().Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		return writeError(ctx, http.StatusNotFound, "road segment not found")
	}
	if err != nil {
		return fmt.Errorf("load road segment: %w", err)
	}
	return ctx.JSON(http.StatusOK, roadResponse(road))
}

func (s *Server) UpdateRoadSegment(ctx echo.Context, id openapi.EntityID) error {
	var input openapi.RoadLoadUpdate
	if err := ctx.Bind(&input); err != nil {
		return writeError(ctx, http.StatusBadRequest, "invalid JSON body")
	}
	if input.CurrentLoad < 0 || math.IsNaN(input.CurrentLoad) || math.IsInf(input.CurrentLoad, 0) {
		return writeError(ctx, http.StatusUnprocessableEntity, "currentLoad must be a non-negative number")
	}
	road, err := s.store.UpdateRoadLoad(ctx.Request().Context(), id, input.CurrentLoad)
	if errors.Is(err, sql.ErrNoRows) {
		return writeError(ctx, http.StatusNotFound, "road segment not found")
	}
	if err != nil {
		return fmt.Errorf("update road segment: %w", err)
	}
	return ctx.JSON(http.StatusOK, roadResponse(road))
}

func (s *Server) CreateRoute(ctx echo.Context) error {
	var input openapi.RouteRequest
	if err := ctx.Bind(&input); err != nil {
		return writeError(ctx, http.StatusBadRequest, "invalid JSON body")
	}
	if len(input.Origin) != 2 || len(input.Destination) != 2 ||
		!validCoordinates(input.Origin[0], input.Origin[1]) ||
		!validCoordinates(input.Destination[0], input.Destination[1]) {
		return writeError(ctx, http.StatusUnprocessableEntity, "invalid route coordinates")
	}
	request := RouteRequest{
		Origin:      [2]float64{input.Origin[0], input.Origin[1]},
		Destination: [2]float64{input.Destination[0], input.Destination[1]},
	}
	route, err := s.valhalla.Route(ctx.Request().Context(), request)
	if err != nil {
		slog.Warn("Valhalla route unavailable; returning preview", "error", err)
		route = previewRoute(request)
	}
	coordinates := make([]openapi.Coordinates, 0, len(route.Geometry.Coordinates))
	for _, point := range route.Geometry.Coordinates {
		coordinates = append(coordinates, openapi.Coordinates{point[0], point[1]})
	}
	source := openapi.Valhalla
	if route.Source == "preview" {
		source = openapi.Preview
	}
	var warning *string
	if route.Warning != "" {
		warning = &route.Warning
	}
	return ctx.JSON(http.StatusOK, openapi.RouteResponse{
		Geometry:   openapi.RouteGeometry{Type: openapi.LineString, Coordinates: coordinates},
		DistanceKm: route.DistanceKM, DurationSeconds: route.DurationSeconds,
		Source: source, Warning: warning,
	})
}

func markerResponse(marker store.Marker) openapi.Marker {
	return openapi.Marker{
		Id: marker.ID, Title: marker.Title, MarkerType: marker.MarkerType,
		Description: marker.Description, Longitude: marker.Longitude, Latitude: marker.Latitude,
	}
}

func roadResponse(road store.RoadSegment) openapi.RoadSegment {
	return openapi.RoadSegment{
		Id: road.ID, Name: road.Name, HighwayType: road.HighwayType, Lanes: road.Lanes,
		MaxSpeed: road.MaxSpeed, Capacity: road.Capacity, CurrentLoad: road.CurrentLoad,
		LoadFactor: road.LoadFactor,
	}
}

func validCoordinates(longitude, latitude float64) bool {
	return longitude >= -180 && longitude <= 180 && latitude >= -90 && latitude <= 90 &&
		!math.IsNaN(longitude) && !math.IsNaN(latitude)
}

func writeError(ctx echo.Context, status int, message string) error {
	return ctx.JSON(status, openapi.Error{Error: message})
}

func requestLogger(next echo.HandlerFunc) echo.HandlerFunc {
	return func(ctx echo.Context) error {
		started := time.Now()
		err := next(ctx)
		slog.Info("request", "method", ctx.Request().Method, "path", ctx.Request().URL.Path,
			"status", ctx.Response().Status, "duration", time.Since(started))
		return err
	}
}

func httpErrorHandler(err error, ctx echo.Context) {
	if ctx.Response().Committed {
		return
	}
	status := http.StatusInternalServerError
	message := "internal server error"
	var httpError *echo.HTTPError
	if errors.As(err, &httpError) {
		status = httpError.Code
		message = fmt.Sprint(httpError.Message)
	} else {
		slog.Error("request failed", "error", err)
	}
	_ = writeError(ctx, status, message)
}

func previewRoute(request RouteRequest) RouteResponse {
	distance := haversine(request.Origin, request.Destination)
	return RouteResponse{
		Geometry: RouteGeometry{
			Type:        "LineString",
			Coordinates: [][2]float64{request.Origin, request.Destination},
		},
		DistanceKM:      distance,
		DurationSeconds: distance / 35 * 3600,
		Source:          "preview",
		Warning:         "Не удалось получить маршрут от Valhalla. Показана прямая линия.",
	}
}

func haversine(a, b [2]float64) float64 {
	lat1, lat2 := a[1]*math.Pi/180, b[1]*math.Pi/180
	dLat := (b[1] - a[1]) * math.Pi / 180
	dLon := (b[0] - a[0]) * math.Pi / 180
	h := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1)*math.Cos(lat2)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 6371 * 2 * math.Atan2(math.Sqrt(h), math.Sqrt(1-h))
}
