package api

import (
	"math"
	"testing"
)

func TestValidCoordinates(t *testing.T) {
	tests := []struct {
		name           string
		longitude, lat float64
		want           bool
	}{
		{name: "Moscow", longitude: 37.6176, lat: 55.7558, want: true},
		{name: "longitude boundary", longitude: 180, lat: 0, want: true},
		{name: "longitude outside", longitude: 180.1, lat: 0, want: false},
		{name: "latitude outside", longitude: 0, lat: -90.1, want: false},
		{name: "NaN", longitude: math.NaN(), lat: 0, want: false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := validCoordinates(test.longitude, test.lat); got != test.want {
				t.Fatalf("validCoordinates(%v, %v) = %v, want %v", test.longitude, test.lat, got, test.want)
			}
		})
	}
}

func TestPreviewRoute(t *testing.T) {
	request := RouteRequest{
		Origin:      [2]float64{37.6176, 55.7558},
		Destination: [2]float64{37.6390, 55.7460},
	}
	response := previewRoute(request)

	if response.Source != "preview" || len(response.Geometry.Coordinates) != 2 {
		t.Fatalf("unexpected preview response: %#v", response)
	}
	if response.DistanceKM <= 0 || response.DurationSeconds <= 0 || response.Warning == "" {
		t.Fatalf("preview route must contain positive metrics and a warning: %#v", response)
	}
}
