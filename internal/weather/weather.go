package weather

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"charm.land/log/v2"
	"github.com/damongolding/immich-kiosk/internal/config"
)

const (
	MetricSystem                     = "metric"
	ImperialSystem                   = "imperial"
	APINameKeyword                   = "-api"
	WeatherRotation                  = "rotate"
	WeatherParam                     = "weather"
	WeatherRotationParam             = "weather_rotation"
	WeatherRotationIntervalParam     = "rotation_interval"
	WeatherShowHumidityParam         = "weather_show_humidity"
	WeatherShowWindParam             = "weather_show_wind"
	WeatherShowWindDirectionParam    = "weather_show_wind_direction"
	WeatherShowVisibilityParam       = "weather_show_visibility"
	WeatherShowTemperatureRangeParam = "weather_show_temperature_range"
	WeatherShowForecastParam         = "weather_show_forecast"
	WeatherRoundTemperatureParam     = "weather_round_temperature"

	VarCompassDirection = "Var"
)

var (
	weatherDataStore  sync.Map
	defaultLocationMu sync.RWMutex
	defaultLocation   string

	httpTransport = &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConns:        100,
		IdleConnTimeout:     90 * time.Second,
		DisableKeepAlives:   false,
		MaxIdleConnsPerHost: 100,
		DialContext: (&net.Dialer{
			Timeout:   30 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	httpClient = &http.Client{
		Transport: httpTransport,
		Timeout:   30 * time.Second,
	}
)

type LocationRotate struct {
	mu    sync.RWMutex
	items []string
}

func (s *LocationRotate) Append(item string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.Contains(s.items, item) {
		return
	}
	s.items = append(s.items, item)
}

func (s *LocationRotate) Get(i int) string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if len(s.items) == 0 || i >= len(s.items) || i < 0 {
		return ""
	}

	return s.items[i]
}

func (s *LocationRotate) Next(i int) (int, string) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if len(s.items) == 0 {
		return 0, ""
	}

	if i < 0 || i >= len(s.items) {
		return 0, s.items[0]
	}

	n := i + 1
	if n >= len(s.items) {
		return 0, s.items[0]
	}
	return n, s.items[n]
}

var LocationRotator = &LocationRotate{}

type ForecastData struct {
	Daily       []DailySummary
	Next24hHigh float64
	Next24hLow  float64
}

type Location struct {
	Name             string
	Lat              string
	Lon              string
	API              string
	Unit             string
	Lang             string
	Show             config.WeatherLocationStatOptions
	ShowForecast     bool
	Forecast         ForecastData
	RoundTemp        bool
	CustomWeatherURL string
	Weather
}

type Weather struct {
	Base       string `json:"base"`
	Name       string `json:"name"`
	Data       []Data `json:"weather"`
	Sys        Sys    `json:"sys"`
	Main       Main   `json:"main"`
	Wind       Wind   `json:"wind"`
	Coord      Coord  `json:"coord"`
	Visibility int    `json:"visibility"`
	Clouds     Clouds `json:"clouds"`
	DT         int64  `json:"dt"`
	Timezone   int    `json:"timezone"`
	ID         int    `json:"id"`
	Cod        int    `json:"cod"`
}

type Forecast struct {
	List []Weather `json:"list"`
}

type DailySummary struct {
	Date        time.Time
	DateStr     string
	MaxTemp     float64
	WeatherIcon int
}

type Coord struct {
	Lon float64 `json:"lon"`
	Lat float64 `json:"lat"`
}

type Data struct {
	Main        string `json:"main"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	ID          int    `json:"id"`
}

type Main struct {
	Temp      float64 `json:"temp"`
	FeelsLike float64 `json:"feels_like"`
	TempMin   float64 `json:"temp_min"`
	TempMax   float64 `json:"temp_max"`
	Pressure  int     `json:"pressure"`
	Humidity  int     `json:"humidity"`
	SeaLevel  int     `json:"sea_level"`
	GrndLevel int     `json:"grnd_level"`
}

type Wind struct {
	Speed float64 `json:"speed"`
	Deg   int     `json:"deg"`
	Gust  float64 `json:"gust"`
}

type Clouds struct {
	All int `json:"all"`
}

type Sys struct {
	Country string `json:"country"`
	Type    int    `json:"type"`
	ID      int    `json:"id"`
	Sunrise int    `json:"sunrise"`
	Sunset  int    `json:"sunset"`
}

func DefaultLocation() string {
	defaultLocationMu.RLock()
	defer defaultLocationMu.RUnlock()
	return defaultLocation
}

func SetDefaultLocation(location string) {
	defaultLocationMu.Lock()
	defer defaultLocationMu.Unlock()
	defaultLocation = location
}

// addWeatherLocation is the internal worker that manages a single location.
// It fetches initial data, then updates weather every 10 minutes and, if enabled, forecast on its own ticker.
func addWeatherLocation(ctx context.Context, location config.WeatherLocation, withForecast bool) {
	if location.Default && DefaultLocation() == "" {
		SetDefaultLocation(location.Name)
		log.Info("Set default weather location", "name", location.Name)
	}

	weatherTicker := time.NewTicker(time.Minute * 10)
	defer weatherTicker.Stop()

	var forecastTicker *time.Ticker
	if withForecast {
		forecastTicker = time.NewTicker(time.Hour * 3)
		defer forecastTicker.Stop()
	}

	w := &Location{
		Name:             location.Name,
		Lat:              location.Lat,
		Lon:              location.Lon,
		API:              location.API,
		Unit:             location.Unit,
		Lang:             location.Lang,
		RoundTemp:        location.RoundTemp,
		CustomWeatherURL: location.CustomWeatherURL,
		ShowForecast:     location.Forecast,
		Show:             location.Show,
	}

	weatherDataStore.Store(strings.ToLower(w.Name), *w)
	LocationRotator.Append(w.Name)

	// Run once immediately
	log.Debug("Getting initial weather for", "name", w.Name)
	newWeatherInit, newWeatherInitErr := w.updateWeather(ctx)
	if newWeatherInitErr != nil {
		log.Error("Failed to update initial weather", "name", w.Name, "error", newWeatherInitErr)
	} else {
		weatherDataStore.Store(strings.ToLower(w.Name), newWeatherInit)
		log.Debug("Retrieved initial weather for", "name", w.Name)
	}

	if withForecast {
		// Run once immediately
		log.Debug("Getting initial forecast for", "name", w.Name)
		newForecastInit, newForecastInitErr := w.updateForecast(ctx)
		if newForecastInitErr != nil {
			log.Error("Failed to update initial forecast", "name", w.Name, "error", newForecastInitErr)
		} else {
			weatherDataStore.Store(strings.ToLower(w.Name), newForecastInit)
			log.Debug("Retrieved initial forecast for", "name", w.Name)
		}
	}

	var forecastCh <-chan time.Time
	if withForecast && forecastTicker != nil {
		forecastCh = forecastTicker.C
	}
	for {
		select {
		case <-ctx.Done():
			log.Debug("Stopping weather updates for", "name", w.Name)
			return
		case <-weatherTicker.C:
			log.Debug("Getting weather for", "name", w.Name)
			if newWeather, err := w.updateWeather(ctx); err != nil {
				log.Error("Failed to update weather", "name", w.Name, "error", err)
			} else {
				weatherDataStore.Store(strings.ToLower(w.Name), newWeather)
				log.Debug("Retrieved weather for", "name", w.Name)
			}
		case <-forecastCh:
			log.Debug("Getting forecast for", "name", w.Name)
			if newForecast, err := w.updateForecast(ctx); err != nil {
				log.Error("Failed to update forecast", "name", w.Name, "error", err)
			} else {
				weatherDataStore.Store(strings.ToLower(w.Name), newForecast)
				log.Debug("Retrieved forecast for", "name", w.Name)
			}
		}
	}
}

// AddWeatherLocation adds a new weather-only location (no forecast).
func AddWeatherLocation(ctx context.Context, location config.WeatherLocation) {
	addWeatherLocation(ctx, location, false)
}

// AddWeatherLocationWithForecast adds a new location and enables periodic forecast updates.
func AddWeatherLocationWithForecast(ctx context.Context, location config.WeatherLocation) {
	addWeatherLocation(ctx, location, true)
}

// CompassDirection converts the wind direction in degrees to a cardinal or intercardinal direction string (N, NE, E, SE, S, SW, W, NW).
// Returns "Var" if the degree value is outside the 0–360 range.
func (w Wind) CompassDirection() string {
	if w.Deg < 0 || w.Deg > 360 {
		return VarCompassDirection
	}
	directions := []string{"N", "NE", "E", "SE", "S", "SW", "W", "NW"}
	idx := int(math.Round(float64(w.Deg)/45)) % 8
	return directions[idx]
}

// CurrentWeather retrieves the current weather data for a given location name.
// Returns a WeatherLocation struct containing the weather data, or an empty struct if not found.
func CurrentWeather(name string) Location {
	value, ok := weatherDataStore.Load(strings.ToLower(name))
	if !ok {
		return Location{}
	}
	loc, ok := value.(Location)
	if !ok {
		return Location{}
	}
	return loc
}

// fetchWeatherData is a generic function to fetch weather or forecast data from the OpenWeatherMap API.
// The 'endpoint' argument should be either "weather" or "forecast".
// The 'result' argument should be a pointer to the struct to unmarshal into (Weather or Forecast).
func (w *Location) fetchWeatherData(ctx context.Context, endpoint string, result any) error {
	apiURL := url.URL{
		Scheme: "https",
		Host:   "api.openweathermap.org",
		Path:   fmt.Sprintf("data/2.5/%s", endpoint),
	}

	// Build query string
	q := url.Values{}
	q.Set("appid", w.API)
	q.Set("lat", w.Lat)
	q.Set("lon", w.Lon)
	q.Set("units", w.Unit)
	q.Set("lang", w.Lang)

	apiURL.RawQuery = q.Encode()

	// Prepare a redacted URL for logging (avoid leaking API key)
	apiURLForLog := apiURL
	qLog := apiURLForLog.Query()
	qLog.Set("appid", "REDACTED")
	apiURLForLog.RawQuery = qLog.Encode()

	client := httpClient
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL.String(), nil)
	if err != nil {
		log.Error(err)
		return err
	}

	req.Header.Add("Accept", "application/json")

	var res *http.Response
	for attempt := range 3 {
		res, err = client.Do(req)
		if err == nil {
			break
		}

		// Redact the URL in the error
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			urlErr.URL = apiURLForLog.String()
		}

		// Log attempts as 1-based for clarity
		log.Error("Request failed, retrying", "attempt", attempt+1, "url", apiURLForLog.String(), "err", err)

		backoff := time.Duration(1<<attempt) * time.Second
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
	}

	if err != nil {
		log.Error("Request failed after retries", "url", apiURLForLog.String(), "err", err)
		return err
	}

	defer res.Body.Close()

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		bodyPreview, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		err = fmt.Errorf("unexpected status code: %d, body: %s",
			res.StatusCode, strings.TrimSpace(string(bodyPreview)))
		log.Error("OpenWeatherMap API error",
			"url", apiURLForLog.String(),
			"status", res.StatusCode,
			"body", string(bodyPreview))
		return err
	}

	decErr := json.NewDecoder(res.Body).Decode(result)
	if decErr != nil {
		log.Error("fetchWeatherData", "err", decErr)
		return decErr
	}

	return nil
}

func (w *Location) fetchCustomWeatherData(ctx context.Context, customURL string, result any) error {
	client := httpClient
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, customURL, nil)
	if err != nil {
		log.Error(err)
		return err
	}

	req.Header.Add("Accept", "application/json")

	var res *http.Response
	for attempt := range 3 {
		res, err = client.Do(req)
		if err == nil {
			break
		}
		// Log attempts as 1-based for clarity
		log.Error("Request failed, retrying", "attempt", attempt+1, "url", customURL, "err", err)

		backoff := time.Duration(1<<attempt) * time.Second
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
	}

	if err != nil {
		log.Error("Request failed after retries", "url", customURL, "err", err)
		return err
	}

	defer res.Body.Close()

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		bodyPreview, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		err = fmt.Errorf("unexpected status code: %d, body: %s",
			res.StatusCode, strings.TrimSpace(string(bodyPreview)))
		log.Error("Custom API error",
			"url", customURL,
			"status", res.StatusCode,
			"body", string(bodyPreview))
		return err
	}

	decErr := json.NewDecoder(res.Body).Decode(result)
	if decErr != nil {
		log.Error("fetchCustomWeatherData", "err", decErr)
		return decErr
	}

	return nil
}

// updateWeather fetches new weather data from the OpenWeatherMap API for this location.
// Returns the updated Location and any error that occurred.
func (w *Location) updateWeather(ctx context.Context) (Location, error) {
	var newWeather Weather

	if w.CustomWeatherURL != "" {
		err := w.fetchCustomWeatherData(ctx, w.CustomWeatherURL, &newWeather)
		if err != nil {
			return *w, err
		}
		w.Weather = newWeather
		return *w, nil
	}

	err := w.fetchWeatherData(ctx, "weather", &newWeather)
	if err != nil {
		return *w, err
	}
	w.Weather = newWeather
	return *w, nil
}

// updateForecast fetches new forecast data from the OpenWeatherMap API for this location.
// Returns the updated Location and any error that occurred.
func (w *Location) updateForecast(ctx context.Context) (Location, error) {
	var newForecast Forecast

	if w.CustomWeatherURL != "" {
		err := w.fetchCustomWeatherData(ctx, w.CustomWeatherURL, &newForecast)
		if err != nil {
			return *w, err
		}
		w.Forecast = processForecast(newForecast, w.Timezone)
		return *w, nil
	}

	err := w.fetchWeatherData(ctx, "forecast", &newForecast)
	if err != nil {
		return *w, err
	}
	w.Forecast = processForecast(newForecast, w.Timezone)
	return *w, nil
}

func processForecast(forecast Forecast, tzOffsetSeconds int) ForecastData {
	loc := time.FixedZone("owm", tzOffsetSeconds)
	// Today’s date at midnight in location zone
	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

	daily := make(map[string]*DailySummary)
	weatherCounts := make(map[string]map[int]int)

	for _, item := range forecast.List {
		itemTime := time.Unix(item.DT, 0).In(loc)
		itemDate := time.Date(itemTime.Year(), itemTime.Month(), itemTime.Day(), 0, 0, 0, 0, loc)

		// Skip today and past
		if !itemDate.After(today) {
			continue
		}

		dateStr := itemDate.Format("2006-01-02")

		// Init if not exists
		if _, ok := daily[dateStr]; !ok {
			// Default to clear sky (800) if no descriptors
			iconID := 800
			if len(item.Data) > 0 {
				iconID = item.Data[0].ID
			}
			daily[dateStr] = &DailySummary{
				Date:        itemDate,
				DateStr:     dateStr,
				MaxTemp:     item.Main.TempMax,
				WeatherIcon: iconID,
			}
			weatherCounts[dateStr] = make(map[int]int)
		}

		// Update max temp
		if item.Main.TempMax > daily[dateStr].MaxTemp {
			daily[dateStr].MaxTemp = item.Main.TempMax
		}

		// Count weather.id
		weatherID := daily[dateStr].WeatherIcon
		if len(item.Data) > 0 {
			weatherID = item.Data[0].ID
		}
		weatherCounts[dateStr][weatherID]++

		// Update most common
		maxCount := 0
		mostCommon := daily[dateStr].WeatherIcon
		for w, c := range weatherCounts[dateStr] {
			if c > maxCount {
				maxCount = c
				mostCommon = w
			}
		}
		daily[dateStr].WeatherIcon = mostCommon
	}

	// Sort and print
	var summaries []DailySummary
	for _, v := range daily {
		summaries = append(summaries, *v)
	}
	sort.Slice(summaries, func(i, j int) bool {
		return summaries[i].Date.Before(summaries[j].Date)
	})

	n := min(3, len(summaries))
	high, low := computeNext24hTempRange(forecast)
	return ForecastData{
		Daily:       summaries[:n],
		Next24hHigh: high,
		Next24hLow:  low,
	}
}

// computeNext24hTempRange scans the next 24 hours of forecast intervals and returns
// the highest TempMax and lowest TempMin found. This gives a rolling "high/low for
// the next 24 hours" that is always meaningful regardless of time of day.
func computeNext24hTempRange(forecast Forecast) (float64, float64) {
	now := time.Now()
	cutoff := now.Add(24 * time.Hour)

	var high, low float64
	initialized := false
	for _, item := range forecast.List {
		itemTime := time.Unix(item.DT, 0)
		if itemTime.Before(now) || itemTime.After(cutoff) {
			continue
		}
		if !initialized {
			high = item.Main.TempMax
			low = item.Main.TempMin
			initialized = true
		} else {
			if item.Main.TempMax > high {
				high = item.Main.TempMax
			}
			if item.Main.TempMin < low {
				low = item.Main.TempMin
			}
		}
	}
	return high, low
}

// ApplyURLOverrides applies per-request weather display options without
// changing the stored weather data or the global configuration.
func ApplyURLOverrides(location Location, values url.Values) Location {
	applyBool := func(key string, field *bool) {
		param := values.Get(key)
		if param == "" {
			return
		}

		value, err := strconv.ParseBool(param)
		if err != nil {
			return
		}

		*field = value
	}

	applyBool(WeatherShowHumidityParam, &location.Show.Humidity)
	applyBool(WeatherShowWindParam, &location.Show.Wind)
	applyBool(WeatherShowWindDirectionParam, &location.Show.WindDirection)
	applyBool(WeatherShowVisibilityParam, &location.Show.Visibility)
	applyBool(WeatherShowTemperatureRangeParam, &location.Show.TemperatureRange)
	applyBool(WeatherShowForecastParam, &location.ShowForecast)
	applyBool(WeatherRoundTemperatureParam, &location.RoundTemp)

	return location
}
