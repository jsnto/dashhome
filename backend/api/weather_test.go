package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jsnto/dashhome/backend/config"
)

// --- the WMO code mapping --------------------------------------------------

func TestConditionForCode(t *testing.T) {
	cases := []struct {
		code int
		want string
	}{
		{0, WeatherConditionClear},
		{1, WeatherConditionPartly},
		{2, WeatherConditionCloudy},
		{3, WeatherConditionCloudy},
		{45, WeatherConditionFog},
		{48, WeatherConditionFog},
		{51, WeatherConditionRain}, // drizzle
		{53, WeatherConditionRain},
		{55, WeatherConditionRain},
		{56, WeatherConditionRain}, // freezing drizzle
		{57, WeatherConditionRain},
		{61, WeatherConditionRain},
		{63, WeatherConditionRain},
		{65, WeatherConditionRain},
		{66, WeatherConditionRain}, // freezing rain
		{67, WeatherConditionRain},
		{80, WeatherConditionRain}, // rain showers
		{81, WeatherConditionRain},
		{82, WeatherConditionRain},
		{95, WeatherConditionRain}, // thunderstorm
		{96, WeatherConditionRain},
		{99, WeatherConditionRain},
		{71, WeatherConditionSnow}, // snow grains
		{72, WeatherConditionSnow},
		{73, WeatherConditionSnow},
		{75, WeatherConditionSnow}, // snow showers
		{77, WeatherConditionSnow},
		{85, WeatherConditionSnow},
		{86, WeatherConditionSnow},
		{-1, WeatherConditionUnknown},
		{100, WeatherConditionUnknown},
	}
	for _, c := range cases {
		if got := conditionForCode(c.code); got != c.want {
			t.Errorf("conditionForCode(%d) = %q, want %q", c.code, got, c.want)
		}
	}
}

// --- the Open-Meteo source ---------------------------------------------------

func TestOpenMeteoSourceFetchesAndParses(t *testing.T) {
	var gotPath, gotQuery string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"current": {"temperature_2m": -2.5, "weather_code": 73}}`))
	}))
	defer upstream.Close()

	src := &openMeteoSource{http: upstream.Client(), base: upstream.URL + "/v1/forecast"}
	code, temp, err := src.Current(context.Background(), 47.1, 8.4)
	if err != nil {
		t.Fatalf("Current: %v", err)
	}
	if code != 73 || temp != -2.5 {
		t.Errorf("Current = (%d, %v), want (73, -2.5)", code, temp)
	}
	if gotPath != "/v1/forecast" {
		t.Errorf("path = %q, want /v1/forecast", gotPath)
	}
	// The keyless current-weather query: the location and the two
	// current fields (temperature_2m, weather_code).
	q := gotQuery
	for _, want := range []string{"latitude=47.1", "longitude=8.4", "current=temperature_2m"} {
		if !strings.Contains(q, want) {
			t.Errorf("query %q missing %q", q, want)
		}
	}
}

func TestOpenMeteoSourceErrors(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusBadGateway)
	}))
	defer upstream.Close()
	src := &openMeteoSource{http: upstream.Client(), base: upstream.URL + "/v1/forecast"}
	if _, _, err := src.Current(context.Background(), 47.1, 8.4); err == nil {
		t.Error("a non-200 upstream must be an error (the service degrades to its cache / unknown)")
	}

	// A malformed answer is an error too.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"foo": 1}`))
	}))
	defer bad.Close()
	badSrc := &openMeteoSource{http: bad.Client(), base: bad.URL + "/v1/forecast"}
	if _, _, err := badSrc.Current(context.Background(), 47.1, 8.4); err == nil {
		t.Error("an answer without the current fields must be an error")
	}
}

// --- the service's cache and degradation -------------------------------------

// fakeWeather is the test WeatherSource: it counts calls and serves the
// configured answer (or error).
type fakeWeather struct {
	mu     sync.Mutex
	calls  int
	code   int
	temp   float64
	fail   bool
	lat    float64
	lon    float64
}

func (f *fakeWeather) Current(ctx context.Context, lat, lon float64) (int, float64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.lat, f.lon = lat, lon
	if f.fail {
		return 0, 0, context.DeadlineExceeded
	}
	return f.code, f.temp, nil
}

// settableClock drives the service's cache and stale window.
type settableClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *settableClock) nowFn() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *settableClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newTestWeatherService(src WeatherSource) (*weatherService, *settableClock) {
	clk := &settableClock{now: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)}
	svc := newWeatherService(src)
	svc.now = clk.nowFn
	return svc, clk
}

func TestWeatherServiceCachesForTheTTL(t *testing.T) {
	src := &fakeWeather{code: 73, temp: -2}
	svc, clk := newTestWeatherService(src)

	rep1 := svc.report(context.Background(), 47.1, 8.4)
	if rep1.Condition != WeatherConditionSnow || rep1.Status != "ok" || rep1.Stale {
		t.Fatalf("first report = %+v, want a fresh snow report", rep1)
	}
	if rep1.Lat == nil || *rep1.Lat != 47.1 || rep1.Lon == nil || *rep1.Lon != 8.4 {
		t.Errorf("report location = (%v, %v), want (47.1, 8.4)", rep1.Lat, rep1.Lon)
	}
	if rep1.TempC == nil || *rep1.TempC != -2 {
		t.Errorf("report temperature = %v, want -2", rep1.TempC)
	}

	// Within the TTL: the cache answers, the upstream is not called
	// again (the board's poll stays cheap while the condition is fresh).
	rep2 := svc.report(context.Background(), 47.1, 8.4)
	if src.calls != 1 {
		t.Errorf("upstream calls = %d after a cached read, want 1", src.calls)
	}
	if *rep2.FetchedAt != *rep1.FetchedAt {
		t.Errorf("the cached report must carry the original fetch time (%v), not a new one (%v)", *rep1.FetchedAt, *rep2.FetchedAt)
	}

	// Past the TTL: the upstream is consulted again.
	clk.advance(weatherCacheTTL + time.Minute)
	svc.report(context.Background(), 47.1, 8.4)
	if src.calls != 2 {
		t.Errorf("upstream calls = %d after the TTL elapsed, want 2", src.calls)
	}
}

func TestWeatherServiceCacheIsPerLocation(t *testing.T) {
	src := &fakeWeather{code: 73, temp: -2}
	svc, _ := newTestWeatherService(src)

	svc.report(context.Background(), 47.1, 8.4) // fetches location A
	// A DIFFERENT location (a save in the settings) is not served
	// location A's cached answer: the upstream is consulted.
	svc.report(context.Background(), 48.85, 2.35)
	if src.calls != 2 {
		t.Errorf("upstream calls = %d after a location change, want 2 (a location change is not a cache hit)", src.calls)
	}
}

func TestWeatherServiceDoesNotServeAnotherLocationsStaleCache(t *testing.T) {
	src := &fakeWeather{code: 73, temp: -2}
	svc, clk := newTestWeatherService(src)
	svc.report(context.Background(), 47.1, 8.4) // location A's last good fetch

	// The source goes down well after the TTL: a DIFFERENT location
	// must not be served location A's stale answer (it is not the
	// board's weather) - it degrades to unknown/unavailable.
	clk.advance(weatherCacheTTL + time.Minute)
	src.fail = true
	rep := svc.report(context.Background(), 48.85, 2.35)
	if rep.Condition != WeatherConditionUnknown || rep.Status != "unavailable" || rep.Stale {
		t.Errorf("report for the new location with a down source = %+v, want unknown/unavailable (never another location's cache)", rep)
	}
}

func TestWeatherServiceServesTheStaleCacheOnFailure(t *testing.T) {
	src := &fakeWeather{code: 73, temp: -2}
	svc, clk := newTestWeatherService(src)
	if rep := svc.report(context.Background(), 47.1, 8.4); rep.Condition != WeatherConditionSnow {
		t.Fatalf("first report = %+v, want snow", rep)
	}

	// The source goes down well after the TTL (but inside the stale
	// window): the last honest state is served, flagged stale.
	clk.advance(weatherCacheTTL + time.Minute)
	src.fail = true
	rep := svc.report(context.Background(), 47.1, 8.4)
	if rep.Condition != WeatherConditionSnow || !rep.Stale || rep.Status != "ok" {
		t.Errorf("degraded report = %+v, want the stale snow cache (stale: true, status ok)", rep)
	}

	// Beyond the stale window: the degradation is condition "unknown"
	// (the client leaves the selected static theme standing).
	clk.advance(weatherStaleWindow)
	rep = svc.report(context.Background(), 47.1, 8.4)
	if rep.Condition != WeatherConditionUnknown || rep.Status != "unavailable" {
		t.Errorf("report beyond the stale window = %+v, want unknown/unavailable", rep)
	}
}

func TestWeatherServiceStartsUnavailableWithoutCache(t *testing.T) {
	src := &fakeWeather{fail: true}
	svc, _ := newTestWeatherService(src)
	rep := svc.report(context.Background(), 47.1, 8.4)
	if rep.Condition != WeatherConditionUnknown || rep.Status != "unavailable" {
		t.Errorf("report with a down source and no cache = %+v, want unknown/unavailable", rep)
	}
}

// --- the routes ----------------------------------------------------------------

func weatherTestServer(t *testing.T, boardFile string, src WeatherSource) (*Server, *httptest.Server) {
	t.Helper()
	t.Setenv("CONFIG_FILE", boardFile)
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	srv := NewServer(cfg, nil, nil, nil, nil, nil, mustStore(t), nil)
	if src != nil {
		srv.SetWeatherSource(src)
	}
	ts := httptest.NewServer(srv.Engine())
	t.Cleanup(ts.Close)
	return srv, ts
}

func TestGetWeatherNoLocation(t *testing.T) {
	_, ts := weatherTestServer(t, filepath.Join(t.TempDir(), "nope.json"), nil)
	res, err := http.Get(ts.URL + "/api/weather")
	if err != nil {
		t.Fatalf("GET /api/weather: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 (no location is a normal state, not an error)", res.StatusCode)
	}
	var rep WeatherReport
	if err := json.NewDecoder(res.Body).Decode(&rep); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if rep.Status != "no_location" || rep.Condition != WeatherConditionUnknown {
		t.Errorf("report = %+v, want no_location/unknown", rep)
	}
}

func TestGetWeatherServesTheCurrentCondition(t *testing.T) {
	file := filepath.Join(t.TempDir(), "dashhome.json")
	mustWriteBoard(t, file, `{ "weather": { "lat": 47.1, "lon": 8.4 } }`)
	_, ts := weatherTestServer(t, file, &fakeWeather{code: 73, temp: -2})

	res, err := http.Get(ts.URL + "/api/weather")
	if err != nil {
		t.Fatalf("GET /api/weather: %v", err)
	}
	defer res.Body.Close()
	var rep WeatherReport
	if err := json.NewDecoder(res.Body).Decode(&rep); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if rep.Status != "ok" || rep.Condition != WeatherConditionSnow {
		t.Errorf("report = %+v, want ok/snow", rep)
	}
	if rep.Lat == nil || *rep.Lat != 47.1 || rep.Lon == nil || *rep.Lon != 8.4 {
		t.Errorf("report location = (%v, %v), want the board's (47.1, 8.4)", rep.Lat, rep.Lon)
	}
}

func TestGetWeatherDegradesWithNoErrorSurface(t *testing.T) {
	file := filepath.Join(t.TempDir(), "dashhome.json")
	mustWriteBoard(t, file, `{ "weather": { "lat": 47.1, "lon": 8.4 } }`)
	_, ts := weatherTestServer(t, file, &fakeWeather{fail: true})

	res, err := http.Get(ts.URL + "/api/weather")
	if err != nil {
		t.Fatalf("GET /api/weather: %v", err)
	}
	defer res.Body.Close()
	// The source is down with no cache: a 200 with the degraded answer
	// (the client shows no effect - never an error surface).
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 (a degraded source is not an HTTP error)", res.StatusCode)
	}
	var rep WeatherReport
	if err := json.NewDecoder(res.Body).Decode(&rep); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if rep.Status != "unavailable" || rep.Condition != WeatherConditionUnknown {
		t.Errorf("report = %+v, want unavailable/unknown", rep)
	}
}

func TestPutConfigWeather(t *testing.T) {
	file := filepath.Join(t.TempDir(), "dashhome.json")
	mustWriteBoard(t, file, `{ "refresh_seconds": 30 }`)
	_, ts := weatherTestServer(t, file, nil)

	put := func(body string) (int, map[string]any) {
		req, err := http.NewRequest(http.MethodPut, ts.URL+"/api/config/weather", strings.NewReader(body))
		if err != nil {
			t.Fatalf("PUT /api/config/weather: %v", err)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("PUT /api/config/weather: %v", err)
		}
		defer res.Body.Close()
		var m map[string]any
		if err := json.NewDecoder(res.Body).Decode(&m); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return res.StatusCode, m
	}

	// A save: both coordinates.
	status, m := put(`{ "lat": 47.1, "lon": 8.4 }`)
	if status != http.StatusOK {
		t.Fatalf("save status = %d, want 200", status)
	}
	board := m["board"].(map[string]any)
	weather := board["weather"].(map[string]any)
	if weather["lat"] != 47.1 || weather["lon"] != 8.4 {
		t.Errorf("saved board.weather = %v, want {lat: 47.1, lon: 8.4}", weather)
	}
	if board["refresh_seconds"] != float64(30) {
		t.Errorf("refresh_seconds = %v after the weather save, want 30", board["refresh_seconds"])
	}

	// A lone coordinate is refused (400 bad_weather).
	if status, _ := put(`{ "lat": 47.1 }`); status != http.StatusBadRequest {
		t.Errorf("lone latitude status = %d, want 400", status)
	}
	// An out-of-range one is refused.
	if status, _ := put(`{ "lat": 91, "lon": 8.4 }`); status != http.StatusBadRequest {
		t.Errorf("out-of-range status = %d, want 400", status)
	}
	// A malformed body is refused.
	badReq, err := http.NewRequest(http.MethodPut, ts.URL+"/api/config/weather", strings.NewReader(`{`))
	if err != nil {
		t.Fatalf("PUT: %v", err)
	}
	res, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatalf("PUT: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Errorf("malformed body status = %d, want 400", res.StatusCode)
	}

	// A clear: both null removes the section.
	status, m = put(`{ "lat": null, "lon": null }`)
	if status != http.StatusOK {
		t.Fatalf("clear status = %d, want 200", status)
	}
	board = m["board"].(map[string]any)
	if _, ok := board["weather"]; ok {
		t.Errorf("board.weather present after the clear: %v", board["weather"])
	}
}

func TestPutConfigWeatherNoBoardFile(t *testing.T) {
	// A Server built without a board file path (CONFIG_FILE unset resolves
	// to the documented default, so the no-path state is built directly):
	// the route refuses with 503 no_board_file (the board file is the only
	// durable home for the location).
	cfg := &config.Config{}
	srv := NewServer(cfg, nil, nil, nil, nil, nil, mustStore(t), nil)
	ts := httptest.NewServer(srv.Engine())
	t.Cleanup(ts.Close)
	req, err := http.NewRequest(http.MethodPut, ts.URL+"/api/config/weather", strings.NewReader(`{ "lat": 47.1, "lon": 8.4 }`))
	if err != nil {
		t.Fatalf("PUT: %v", err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT: %v", err)
	}
	defer res.Body.Close()
	defer res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503 (no board file)", res.StatusCode)
	}
	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	if body["error"] != "no_board_file" {
		t.Errorf("error code = %v, want no_board_file", body["error"])
	}
}

// mustWriteBoard writes one board file (the routes' CONFIG_FILE).
func mustWriteBoard(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
