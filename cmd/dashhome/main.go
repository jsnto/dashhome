// dashhome is a home dashboard: Google Calendar, Home Assistant states,
// Hermes chat, and Hermes markdown pushes behind one Go process.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/jsnto/dashhome/backend/api"
	"github.com/jsnto/dashhome/backend/calendar"
	"github.com/jsnto/dashhome/backend/config"
	"github.com/jsnto/dashhome/backend/ha"
	"github.com/jsnto/dashhome/backend/hermes"
	"github.com/jsnto/dashhome/backend/immich"
	"github.com/jsnto/dashhome/backend/store"
)

func main() {
	gin.SetMode(gin.ReleaseMode)

	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	ctx, stop := shutdownContext()
	defer stop()

	// All service integrations resolve their settings on use (the settings
	// UI value, then the environment value, then the documented default),
	// so a value changed in the settings UI takes effect without a restart.
	// Startup notes below reflect the settings as loaded.
	googleDep := calendar.NewProvider(cfg.GoogleSettings)
	if !googleDep.Configured() {
		log.Print("google calendar: not configured")
	}

	haClient := ha.NewClientSettings(cfg.HASettings)
	haSvc := haClient
	haDash := ha.NewDashClientSettings(cfg.HASettings)
	if !cfg.HAConfigured() {
		log.Print("home assistant: not configured")
	}

	hClient := hermes.NewClientSettings(cfg.HermesChatSettings)
	if !cfg.HermesConfigured() {
		log.Print("hermes chat: not configured")
	}

	// The Immich module's slideshow: the server settings (the base URL —
	// the home-lab default when none is stored — and the optional API
	// key) resolve on every request, so a value saved in the settings UI
	// takes effect without a restart. The API key rides only on the
	// backend's server-side calls (the API and the image route); it never
	// reaches the browser.
	immichClient := immich.NewClientSettings(func() immich.ClientSettings {
		set := cfg.ImmichSettings()
		key := ""
		if set.APIKey != nil {
			key = *set.APIKey
		}
		return immich.ClientSettings{BaseURL: set.URL, APIKey: key}
	})
	if !cfg.ImmichConfigured() {
		log.Print("immich: not configured")
	}

	// The dynamic weather theme (GET /api/weather): the board's location
	// (board.weather, else WEATHER_LAT / WEATHER_LON) resolves the
	// current weather server-side (the keyless Open-Meteo endpoint);
	// without a location the route reports "no_location" and the
	// dynamic theme stays off.
	if lat, lon, ok := cfg.WeatherLocation(); ok {
		log.Printf("weather: board location %.4f, %.4f (the dynamic weather theme is live)", lat, lon)
	} else {
		log.Print("weather: no board location set (save the board's location in the settings or set WEATHER_LAT / WEATHER_LON; the dynamic weather theme stays off)")
	}

	pushes, err := store.NewFileStore(filepath.Join(cfg.DataDir, "hermes_pushes"))
	if err != nil {
		log.Fatalf("push store: %v", err)
	}

	srv := api.NewServer(cfg, googleDep, haClient, haSvc, haDash, hClient, pushes, immichClient)
	engine := srv.Engine()
	api.ServeStatic(engine, filepath.Join("frontend", "dist"))

	addr := ":" + cfg.Port
	httpServer := &http.Server{Addr: addr, Handler: engine}
	go func() {
		log.Printf("dashhome listening on http://localhost%s (API under /api)", addr)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()
	<-ctx.Done()
	log.Print("shutting down...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
}

// shutdownContext returns a context cancelled on SIGINT/SIGTERM.
func shutdownContext() (context.Context, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		cancel()
	}()
	return ctx, func() { signal.Stop(sig); cancel() }
}
