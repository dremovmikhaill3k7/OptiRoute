package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type ValhallaClient struct {
	baseURL string
	client  *http.Client
}

type RouteRequest struct {
	Origin      [2]float64 `json:"origin"`
	Destination [2]float64 `json:"destination"`
}

type RouteGeometry struct {
	Type        string       `json:"type"`
	Coordinates [][2]float64 `json:"coordinates"`
}

type RouteResponse struct {
	Geometry        RouteGeometry `json:"geometry"`
	DistanceKM      float64       `json:"distanceKm"`
	DurationSeconds float64       `json:"durationSeconds"`
	Source          string        `json:"source"`
	Warning         string        `json:"warning,omitempty"`
}

type valhallaResponse struct {
	Trip struct {
		Summary struct {
			Length float64 `json:"length"`
			Time   float64 `json:"time"`
		} `json:"summary"`
		Legs []struct {
			Shape string `json:"shape"`
		} `json:"legs"`
	} `json:"trip"`
}

func (v *ValhallaClient) Ping(ctx context.Context) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, v.baseURL+"/status", nil)
	if err != nil {
		return err
	}
	response, err := v.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 {
		return fmt.Errorf("status endpoint returned %s", response.Status)
	}
	return nil
}

func (v *ValhallaClient) Route(ctx context.Context, route RouteRequest) (RouteResponse, error) {
	payload := map[string]any{
		"locations": []map[string]float64{
			{"lon": route.Origin[0], "lat": route.Origin[1]},
			{"lon": route.Destination[0], "lat": route.Destination[1]},
		},
		"costing":      "auto",
		"units":        "kilometers",
		"shape_format": "polyline6",
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return RouteResponse{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, v.baseURL+"/route", bytes.NewReader(body))
	if err != nil {
		return RouteResponse{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := v.client.Do(request)
	if err != nil {
		return RouteResponse{}, err
	}
	defer response.Body.Close()
	if response.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 2048))
		return RouteResponse{}, fmt.Errorf("Valhalla returned %s: %s", response.Status, string(message))
	}
	var decoded valhallaResponse
	if err := json.NewDecoder(response.Body).Decode(&decoded); err != nil {
		return RouteResponse{}, fmt.Errorf("decode Valhalla response: %w", err)
	}

	coordinates := make([][2]float64, 0)
	for index, leg := range decoded.Trip.Legs {
		legCoordinates, err := decodePolyline6(leg.Shape)
		if err != nil {
			return RouteResponse{}, err
		}
		if index > 0 && len(legCoordinates) > 0 {
			legCoordinates = legCoordinates[1:]
		}
		coordinates = append(coordinates, legCoordinates...)
	}
	if len(coordinates) < 2 {
		return RouteResponse{}, fmt.Errorf("Valhalla returned an empty route")
	}
	return RouteResponse{
		Geometry:        RouteGeometry{Type: "LineString", Coordinates: coordinates},
		DistanceKM:      decoded.Trip.Summary.Length,
		DurationSeconds: decoded.Trip.Summary.Time,
		Source:          "valhalla",
	}, nil
}

func decodePolyline6(encoded string) ([][2]float64, error) {
	coordinates := make([][2]float64, 0)
	var latitude, longitude int64
	for index := 0; index < len(encoded); {
		latDelta, next, err := decodePolylineValue(encoded, index)
		if err != nil {
			return nil, err
		}
		index = next
		lonDelta, next, err := decodePolylineValue(encoded, index)
		if err != nil {
			return nil, err
		}
		index = next
		latitude += latDelta
		longitude += lonDelta
		coordinates = append(coordinates, [2]float64{float64(longitude) / 1e6, float64(latitude) / 1e6})
	}
	return coordinates, nil
}

func decodePolylineValue(encoded string, index int) (int64, int, error) {
	var result uint64
	var shift uint
	for {
		if index >= len(encoded) {
			return 0, index, fmt.Errorf("invalid encoded polyline")
		}
		value := uint64(encoded[index] - 63)
		index++
		result |= (value & 0x1f) << shift
		shift += 5
		if value < 0x20 {
			break
		}
		if shift > 60 {
			return 0, index, fmt.Errorf("invalid encoded polyline")
		}
	}
	value := int64(result >> 1)
	if result&1 != 0 {
		value = ^value
	}
	return value, index, nil
}
