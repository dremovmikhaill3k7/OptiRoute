package osmimport

import "testing"

func TestParsePositiveInt(t *testing.T) {
	tests := []struct {
		name     string
		value    string
		fallback int
		want     int
	}{
		{name: "integer", value: "3", fallback: 1, want: 3},
		{name: "decimal comma", value: "2,5", fallback: 1, want: 3},
		{name: "value with suffix", value: "4 lanes", fallback: 1, want: 4},
		{name: "empty", value: "", fallback: 2, want: 2},
		{name: "non-positive", value: "0", fallback: 2, want: 2},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := parsePositiveInt(test.value, test.fallback); got != test.want {
				t.Fatalf("parsePositiveInt(%q) = %d, want %d", test.value, got, test.want)
			}
		})
	}
}

func TestParseSpeed(t *testing.T) {
	if got := parseSpeed("50", 40); got != 50 {
		t.Fatalf("parseSpeed in km/h = %d, want 50", got)
	}
	if got := parseSpeed("30 mph", 40); got != 48 {
		t.Fatalf("parseSpeed in mph = %d, want 48", got)
	}
	if got := parseSpeed("RU:urban", 60); got != 60 {
		t.Fatalf("parseSpeed fallback = %d, want 60", got)
	}
}

func TestLineString(t *testing.T) {
	points := []coordinate{{lon: 37.6176, lat: 55.7558}, {lon: 37.6201, lat: 55.7512}}
	want := "LINESTRING(37.6176000 55.7558000,37.6201000 55.7512000)"
	if got := lineString(points); got != want {
		t.Fatalf("lineString() = %q, want %q", got, want)
	}
}
