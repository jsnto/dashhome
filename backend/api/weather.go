package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/jsnto/dashhome/backend/config"
)

// The dynamic weather theme's condition vocabulary — what the client's
// effect layer understands: "snow" and "rain" drive the weather effect
// (snow / rain on the UI); every other condition — clear, partly cloudy,
// overcast, fog, and "unknown" (no location, source down, unmapped code)
// — leaves the selected static theme standing. The client treats a
// degraded answer exactly like "no effect"; there is no error surface.
const (
	WeatherConditionClear   = "clear"
	WeatherConditionPartly  = "partly"
	WeatherConditionCloudy  = "cloudy"
	WeatherConditionFog     = "fog"
	WeatherConditionRain    = "rain"
	WeatherConditionSnow    = "snow"
	WeatherConditionUnknown = "unknown"
)

// conditionForCode maps one WMO weather interpretation code (the
// Open-Meteo `weather_code` vocabulary) onto the condition vocabulary:
// the snow codes (snow grains / snow / snow showers) to "snow", the
// precipitation codes (drizzle, rain, freezing rain, rain showers,
// thunder) to "rain", the sky codes to their condition, and anything
// else to "unknown" (the client shows no effect).
func conditionForCode(code int) string {
	switch {
	case code == 0:
		return WeatherConditionClear
	case code == 1:
		return WeatherConditionPartly
	case code == 2 || code == 3:
		return WeatherConditionCloudy
	case code == 45 || code == 48:
		return WeatherConditionFog
	case code >= 51 && code <= 57, code >= 61 && code <= 67, code >= 80 && code <= 82, code >= 95 && code <= 99:
		return WeatherConditionRain
	case code >= 71 && code <= 77 || code == 85 || code == 86:
		return WeatherConditionSnow
	default:
		return WeatherConditionUnknown
	}
}

// WeatherReport is the GET /api/weather answer: the board's current
// weather condition (the dynamic theme's signal) with its provenance.
// The endpoint always answers 200 — a degraded source answers with
// condition "unknown" and status "unavailable" (source down, no fresh
// cache) or status "no_location" (no board location set) — so the
// client's only job is "snow/rain → the effect, anything else → the
// selected static theme stands", with no error surface of its own.
type WeatherReport struct {
	Source    string   `json:"source"`
	Lat       *float64 `json:"lat"`
	Lon       *float64 `json:"lon"`
	Condition string   `json:"condition"`
	TempC     *float64 `json:"temp_c"`
	FetchedAt *string  `json:"fetched_at"`
	Status    string   `json:"status"` // "ok" | "unavailable" | "no_location"
	Stale     bool     `json:"stale,omitempty"`
}

// WeatherSource is the weather upstream. The production implementation
// is the keyless Open-Meteo current-weather endpoint, fetched
// server-side (no key or credential ever rides the route — the answer
// carries only the public forecast fields); the interface is the seam
// the tests drive with a fake upstream.
type WeatherSource interface {
	// Current fetches the current conditions for one location: the WMO
	// weather code and the temperature in celsius.
	Current(ctx context.Context, lat, lon float64) (code int, tempC float64, err error)
}

// The source's name, reported on every answer (the client's settings
// surface shows the provenance; a future source swap is visible).
const weatherSourceName = "open-meteo"

// The cache cadence: the upstream's current weather updates at most
// hourly, so a fifteen-minute server-side cache keeps the endpoint
// cheap (the clients poll every thirty minutes) while the condition
// stays honest. A failure serves the last good fetch while it is within
// the stale window (the effect keeps its last honest state, flagged),
// and beyond that degrades to condition "unknown".
const (
	weatherCacheTTL    = 15 * time.Minute
	weatherStaleWindow = 6 * time.Hour
)

const openMeteoForecastURL = "https://api.open-meteo.com/v1/forecast"

// openMeteoSource is the production WeatherSource: one GET per call to
// the keyless current-weather endpoint.
type openMeteoSource struct {
	http *http.Client
	base string // the upstream's base URL (the tests' seam for a stand-in)
}

func newOpenMeteoSource() *openMeteoSource {
	return &openMeteoSource{http: &http.Client{Timeout: 10 * time.Second}, base: openMeteoForecastURL}
}

// Current fetches the current weather for one location (the Open-Meteo
// current fields: temperature_2m and weather_code).
func (s *openMeteoSource) Current(ctx context.Context, lat, lon float64) (int, float64, error) {
	u := s.base + "?" + url.Values{
		"latitude":  []string{strconv.FormatFloat(lat, 'f', 6, 64)},
		"longitude": []string{strconv.FormatFloat(lon, 'f', 6, 64)},
		"current":   []string{"temperature_2m,weather_code"},
	}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, 0, err
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return 0, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, 0, fmt.Errorf("open-meteo: status %d", resp.StatusCode)
	}
	var body struct {
		Current *struct {
			Temperature2M *float64 `json:"temperature_2m"`
			WeatherCode   *int     `json:"weather_code"`
		} `json:"current"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return 0, 0, err
	}
	if body.Current == nil || body.Current.WeatherCode == nil {
		return 0, 0, fmt.Errorf("open-meteo: no current weather in the answer")
	}
	temp := float64(0)
	if body.Current.Temperature2M != nil {
		temp = *body.Current.Temperature2M
	}
	return *body.Current.WeatherCode, temp, nil
}

// weatherService fronts a WeatherSource with the cache and degradation
// policy above.
type weatherService struct {
	src WeatherSource
	// now is the clock (the test seam for the cache and stale window).
	now func() time.Time
	mu  sync.Mutex
	// last is the last good fetch (status "ok"), lastAt its fetch time,
	// lastLat / lastLon the location it was fetched for: the cache is
	// per-location, so a location change (a save in the settings) is
	// not served the previous location's cached answer.
	last      *WeatherReport
	lastAt    time.Time
	lastLat   float64
	lastLon   float64
}

func newWeatherService(src WeatherSource) *weatherService {
	return &weatherService{src: src, now: time.Now}
}

// setSource swaps the upstream (the tests' seam; called before traffic).
func (s *weatherService) setSource(src WeatherSource) {
	s.mu.Lock()
	s.src = src
	s.mu.Unlock()
}

// report resolves the current weather for one location: a fresh cache
// (younger than weatherCacheTTL, for THIS location) is served as-is;
// otherwise the upstream is fetched — a success refreshes the cache, a
// failure serves the last good fetch for this location while it is
// within the stale window (flagged stale), and beyond that degrades to
// condition "unknown" / status "unavailable" (the client leaves the
// selected static theme standing).
func (s *weatherService) report(ctx context.Context, lat, lon float64) WeatherReport {
	now := s.now()
	s.mu.Lock()
	if s.last != nil && s.lastLat == lat && s.lastLon == lon && now.Sub(s.lastAt) < weatherCacheTTL {
		rep := *s.last
		s.mu.Unlock()
		return rep
	}
	s.mu.Unlock()

	code, temp, err := s.src.Current(ctx, lat, lon)
	if err == nil {
		fetched := now.UTC().Format(time.RFC3339)
		l, t := lat, temp
		rep := WeatherReport{
			Source:    weatherSourceName,
			Lat:       &l,
			Lon:       &lon,
			Condition: conditionForCode(code),
			TempC:     &t,
			FetchedAt: &fetched,
			Status:    "ok",
		}
		s.mu.Lock()
		s.last = &rep
		s.lastAt = now
		s.lastLat = lat
		s.lastLon = lon
		s.mu.Unlock()
		return rep
	}

	// Degraded: the last honest state for this location while it is
	// still fresh enough, else "unknown" (the static theme stands;
	// no error surface). A different location's last fetch is not
	// served (it is not the board's weather).
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last != nil && s.lastLat == lat && s.lastLon == lon && now.Sub(s.lastAt) < weatherStaleWindow {
		rep := *s.last
		rep.Stale = true
		return rep
	}
	return WeatherReport{
		Source:    weatherSourceName,
		Lat:       &lat,
		Lon:       &lon,
		Condition: WeatherConditionUnknown,
		Status:    "unavailable",
	}
}

// noLocationReport is the answer when no board location is set (the
// board.weather section and the WEATHER_LAT / WEATHER_LON values are
// both absent): no upstream call is made and the dynamic theme stays
// off until a location is saved.
func noLocationReport() WeatherReport {
	return WeatherReport{
		Source:    weatherSourceName,
		Condition: WeatherConditionUnknown,
		Status:    "no_location",
	}
}

// --- routes --------------------------------------------------------------

// getWeather answers the board's current weather condition (the dynamic
// theme's signal): the Open-Meteo current weather for the board's
// location (the stored board.weather section, else the WEATHER_LAT /
// WEATHER_LON environment values), fetched server-side with the cache
// and degradation policy above. The route never errors for a degraded
// source: no location set answers status "no_location", a source down
// with no fresh cache answers status "unavailable" — both with
// condition "unknown", so the client leaves the selected static theme
// standing (no error surface). Same exposure as GET /api/config: the
// dashboard has no login; the answer carries no credential (the
// upstream is keyless).
func (s *Server) getWeather(c *gin.Context) {
	lat, lon, ok := s.cfg.WeatherLocation()
	var rep WeatherReport
	if !ok {
		rep = noLocationReport()
	} else {
		rep = s.weather.report(c.Request.Context(), lat, lon)
	}
	c.JSON(http.StatusOK, rep)
}

// putConfigWeather persists the board's weather location (board.weather)
// to the board file: both coordinates together (a save), or both
// omitted/null (a clear, back to the WEATHER_LAT / WEATHER_LON
// environment fallback). A lone coordinate or an out-of-range one is
// refused. Same exposure as the other config endpoints: the dashboard
// itself has no login; the board file is deliberately a non-secret
// config surface.
func (s *Server) putConfigWeather(c *gin.Context) {
	var req struct {
		Lat *float64 `json:"lat"`
		Lon *float64 `json:"lon"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "bad_request",
			`body must be JSON {"lat": 47.1, "lon": 8.4} (both coordinates together, or both null to clear)`)
		return
	}
	if err := s.cfg.SetWeather(req.Lat, req.Lon); err != nil {
		status := http.StatusBadRequest
		code := "bad_weather"
		if errors.Is(err, config.ErrNoBoardFile) {
			status, code = http.StatusServiceUnavailable, "no_board_file"
		} else if errors.Is(err, config.ErrBoardFileNotWritable) {
			status, code = http.StatusServiceUnavailable, "board_file_not_writable"
		}
		fail(c, status, code, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"board": s.boardJSON()})
}
